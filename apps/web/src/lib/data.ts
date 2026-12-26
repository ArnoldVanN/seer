import "server-only"
import { Code, ConnectError } from "@connectrpc/connect"
import { cacheLife } from "next/cache"
import { headers } from "next/headers"
import { notFound } from "next/navigation"
import { publicClient, privateClient } from "./api"
import { toDashboard, toEndpoint, toIncident, toLinks, toMaintenance, toRange, toResult, toSummary } from "./convert"
import type { Viewer } from "./session"
import type { Range, SiteView } from "./types"

// Public data is shared by every visitor, so it's cached briefly on the web
// server. During an outage a status page gets a traffic spike, and this keeps
// that load off the API and database.
const publicLife = { stale: 10, revalidate: 15, expire: 120 }

function orNotFound(err: unknown): never {
  if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
  throw err
}

const DEFAULT_LOGO = { light: "/argus-logo.svg", dark: "/argus-logo-white.svg" }
// Recolors itself for dark browser themes.
const DEFAULT_FAVICON = "/argus-icon.svg"

// ui.logo unset uses Argus's logo pair; "none" hides it; a single custom logo
// is used in both modes unless ui.logoDark is also set.
function resolveLogo(light: string, dark: string): SiteView["logo"] {
  if (light === "none") return null
  if (!light) return { light: DEFAULT_LOGO.light, dark: dark || DEFAULT_LOGO.dark }
  return { light, dark: dark || light }
}

// The hostname the browser used, which picks the site.
export async function requestHost(): Promise<string> {
  const h = await headers()
  return (h.get("x-forwarded-host")?.split(",")[0] || h.get("host") || "").trim().toLowerCase()
}

// Cached per hostname; everything heavier is cached per site key instead, so
// odd Host headers can't multiply the dashboard caches.
export async function getSite(host: string): Promise<SiteView> {
  "use cache"
  cacheLife({ stale: 60, revalidate: 60, expire: 600 })
  const { site } = await publicClient({ host }).getSiteConfig({})
  return {
    key: site?.key ?? "",
    title: site?.title || "Status",
    description: site?.description ?? "",
    logo: resolveLogo(site?.logoUrl ?? "", site?.logoDarkUrl ?? ""),
    faviconUrl: site?.faviconUrl || DEFAULT_FAVICON,
    homeUrl: site?.homeUrl ?? "",
    footer: site?.footer ?? "",
    footerLinks: toLinks(site?.footerLinks ?? []),
    hidePoweredBy: site?.hidePoweredBy ?? false,
    private: site?.private ?? false,
    hasPrivate: site?.hasPrivate ?? false,
    publicOnly: site?.publicOnly ?? false,
    emailSubscribers: site?.emailSubscribers ?? false,
  }
}

export async function currentSite(): Promise<SiteView> {
  return getSite(await requestHost())
}

async function siteKey() {
  return (await currentSite()).key
}

export async function getCustomCss(host: string): Promise<string> {
  "use cache"
  cacheLife({ stale: 60, revalidate: 60, expire: 600 })
  const { site } = await publicClient({ host }).getSiteConfig({})
  return site?.customCss ?? ""
}

export async function listPublicDashboards() {
  return cachedPublicDashboards(await siteKey())
}

async function cachedPublicDashboards(key: string) {
  "use cache"
  cacheLife(publicLife)
  const { dashboards } = await publicClient({ key }).listDashboards({})
  return dashboards.map(toSummary)
}

export async function getPublicDashboard(key: string, range: Range | undefined) {
  return cachedPublicDashboard(await siteKey(), key, range)
}

async function cachedPublicDashboard(site: string, key: string, range: Range | undefined) {
  "use cache"
  cacheLife(publicLife)
  try {
    const { dashboard } = await publicClient({ key: site }).getDashboard({ key, historyRange: toRange(range) })
    return toDashboard(dashboard!)
  } catch (err) {
    orNotFound(err)
  }
}

export async function getPublicEndpoint(key: string, range: Range) {
  return cachedPublicEndpoint(await siteKey(), key, range)
}

async function cachedPublicEndpoint(site: string, key: string, range: Range) {
  "use cache"
  cacheLife(publicLife)
  try {
    const res = await publicClient({ key: site }).getEndpointHistory({ key, historyRange: toRange(range) })
    return {
      endpoint: toEndpoint(res.endpoint!),
      recent: res.recentResults.map(toResult),
      maintenance: res.maintenance.map(toMaintenance),
      incidents: res.incidents.map(toIncident),
      // When this was read, to tell running maintenance from upcoming.
      asOf: Date.now(),
    }
  } catch (err) {
    orNotFound(err)
  }
}

export async function listPublicIncidents(pageToken: string) {
  return cachedPublicIncidents(await siteKey(), pageToken)
}

async function cachedPublicIncidents(site: string, pageToken: string) {
  "use cache"
  cacheLife(publicLife)
  try {
    const res = await publicClient({ key: site }).listIncidents({ pageToken })
    return { incidents: res.incidents.map(toIncident), nextPageToken: res.nextPageToken }
  } catch (err) {
    badToken(err)
  }
}

// id is from the URL. Anything but an ID is not found.
export async function getPublicIncident(id: string) {
  if (!/^\d{1,18}$/.test(id)) notFound()
  return cachedPublicIncident(await siteKey(), id)
}

async function cachedPublicIncident(site: string, id: string) {
  "use cache"
  cacheLife(publicLife)
  try {
    const { incident } = await publicClient({ key: site }).getIncident({ id: BigInt(id) })
    return toIncident(incident!)
  } catch (err) {
    orNotFound(err)
  }
}

// A page token edited by hand is as missing as an unknown page.
function badToken(err: unknown): never {
  if (err instanceof ConnectError && err.code === Code.InvalidArgument) notFound()
  throw err
}

// For badges: null instead of notFound(), since route handlers answer with an
// image either way. Only public endpoints get badges.
export async function getBadgeEndpoint(host: string, key: string, range: Range) {
  return cachedBadgeEndpoint((await getSite(host)).key, key, range)
}

async function cachedBadgeEndpoint(site: string, key: string, range: Range) {
  "use cache"
  cacheLife(publicLife)
  try {
    const { endpoint } = await publicClient({ key: site }).getEndpointHistory({ key, historyRange: toRange(range) })
    return toEndpoint(endpoint!)
  } catch (err) {
    if (err instanceof ConnectError && err.code === Code.NotFound) return null
    throw err
  }
}

// Private data depends on the viewer's groups, so it isn't cached.

export async function listPrivateDashboards(viewer: Viewer) {
  const { dashboards } = await privateClient(viewer, { key: await siteKey() }).listDashboards({})
  return dashboards.map(toSummary)
}

export async function getPrivateDashboard(viewer: Viewer, key: string, range: Range | undefined) {
  try {
    const client = privateClient(viewer, { key: await siteKey() })
    const { dashboard } = await client.getDashboard({ key, historyRange: toRange(range) })
    return toDashboard(dashboard!)
  } catch (err) {
    orNotFound(err)
  }
}

export async function getPrivateEndpoint(viewer: Viewer, key: string, range: Range) {
  try {
    const client = privateClient(viewer, { key: await siteKey() })
    const res = await client.getEndpointHistory({ key, historyRange: toRange(range) })
    return {
      endpoint: toEndpoint(res.endpoint!),
      recent: res.recentResults.map(toResult),
      maintenance: res.maintenance.map(toMaintenance),
      incidents: res.incidents.map(toIncident),
      // When this was read, to tell running maintenance from upcoming.
      asOf: Date.now(),
    }
  } catch (err) {
    orNotFound(err)
  }
}

export async function listPrivateIncidents(viewer: Viewer, pageToken: string) {
  try {
    const res = await privateClient(viewer, { key: await siteKey() }).listIncidents({ pageToken })
    return { incidents: res.incidents.map(toIncident), nextPageToken: res.nextPageToken }
  } catch (err) {
    badToken(err)
  }
}

export async function getPrivateIncident(viewer: Viewer, id: string) {
  if (!/^\d{1,18}$/.test(id)) notFound()
  try {
    const { incident } = await privateClient(viewer, { key: await siteKey() }).getIncident({ id: BigInt(id) })
    return toIncident(incident!)
  } catch (err) {
    orNotFound(err)
  }
}
