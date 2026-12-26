import { create } from "@bufbuild/protobuf"
import { type Site, SiteGitOpsSchema, SiteSchema, SiteSubscribersSchema, SiteUISchema } from "@argus/protos/sites"
import type { Option } from "@/components/config-form"
import { z } from "zod"
import { keyField, lines, linksField, linksToText, parseLinks, REQUIRED } from "./form-fields"
import { canonicalRefs } from "./refs"

const HOSTNAME = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$/

function isIPv6(h: string): boolean {
  const halves = h.split("::")
  if (halves.length > 2) return false
  const groups = halves.flatMap((p) => (p ? p.split(":") : []))
  let count = groups.length
  // An embedded IPv4 address, as in ::ffff:10.0.0.1, takes two groups.
  if (groups.at(-1)?.includes(".")) {
    if (!/^(\d{1,3}\.){3}\d{1,3}$/.test(groups.pop()!)) return false
    count++
  }
  if (!groups.every((g) => /^[0-9a-f]{1,4}$/.test(g))) return false
  return halves.length === 2 ? count <= 7 : count === 8
}

// Mirrors the API's config.ValidHost: a hostname or IP address, with an
// optional port. A bracketed IPv6 address needs the port, as Go's
// net.SplitHostPort does.
function validHost(line: string): boolean {
  let h = line.trim().toLowerCase()
  const split = h.match(/^\[([^\]]*)\]:([^:]*)$/) ?? (h.split(":").length === 2 ? h.match(/^([^:]*):(.*)$/) : null)
  if (split) {
    if (!/^\d+$/.test(split[2]) || Number(split[2]) > 65535) return false
    h = split[1]
  }
  return HOSTNAME.test(h) || isIPv6(h)
}

// The hostname the API stores for a hosts line: lowercase, without the port.
export function normalizeHost(h: string): string {
  const host = h.trim().toLowerCase()
  const bracketed = host.match(/^\[(.+)\](:\d+)?$/)
  return bracketed ? bracketed[1] : host.replace(/:\d+$/, "")
}

// owner/name, as the API's gitops.repo.
const REPO = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/

// The config editor's site form, as plain strings and booleans like the
// endpoint and dashboard forms. Text list fields are one entry per line.
// takenHosts maps the other sites' hosts to their keys, so a host already
// on one of them is caught before saving. The API checks again on save.
export function siteSchemaFor(takenHosts: Record<string, string>) {
  return siteObject(takenHosts).superRefine((f, ctx) => {
    // The field is shown only when email subscribers are enabled, so a hidden
    // invalid value must not block saving.
    if (!subscribersShown(f)) return
    const s = f.maxSubscribers.trim()
    if (s !== "" && !(/^\d+$/.test(s) && Number(s) <= 2_147_483_647)) {
      ctx.addIssue({ code: "custom", path: ["maxSubscribers"], message: "A whole number, or empty for no limit" })
    }
  })
}

function subscribersShown(f: { private: boolean; emailSubscribers: boolean }) {
  return !f.private && f.emailSubscribers
}

function siteObject(takenHosts: Record<string, string>) {
  return z.object({
    key: keyField,
    // API sites come after the config file's, so a site without hosts is
    // never served.
    hosts: z
      .string()
      .refine((s) => lines(s).length > 0, REQUIRED)
      .superRefine((s, ctx) => {
        const hosts = lines(s)
        const bad = hosts.filter((h) => !validHost(h))
        if (bad.length) {
          ctx.addIssue({ code: "custom", message: `Not a hostname: ${bad.join(", ")}. Omit https:// and any path.` })
          return
        }
        // Hosts come from users, so "constructor" must not resolve to an
        // Object.prototype member.
        const taken = hosts.map(normalizeHost).filter((h) => Object.hasOwn(takenHosts, h))
        if (taken.length) {
          ctx.addIssue({
            code: "custom",
            message: taken.map((h) => `${h} is already on site ${takenHosts[h]}.`).join(" "),
          })
        }
      }),
    allDashboards: z.boolean(),
    dashboards: z.array(z.string()),
    private: z.boolean(),
    allowedGroups: z.string(),
    publicOnly: z.boolean(),
    emailSubscribers: z.boolean(),
    maxSubscribers: z.string(),
    title: z.string(),
    description: z.string(),
    logoUrl: z.string(),
    logoDarkUrl: z.string(),
    homeUrl: z.string(),
    faviconUrl: z.string(),
    footer: z.string(),
    footerLinks: linksField,
    poweredBy: z.enum(["inherit", "show", "hide"]),
    customCss: z.string(),
    // The site's GitOps repository. An empty repo means none.
    repo: z.string().refine((s) => s.trim() === "" || REPO.test(s.trim()), "Use owner/name"),
    repoPath: z.string(),
    repoBranch: z.string(),
    repoPrBranch: z.string(),
    repoApiUrl: z.string(),
    repoToken: z.string(),
  })
}

export const siteSchema = siteSchemaFor({})

// Without the refinements of siteSchema, which zod's pick refuses.
export const siteFieldsSchema = siteObject({})

export type SiteFields = z.infer<typeof siteSchema>

export const POWERED_BY_OPTIONS: Option[] = [
  { value: "inherit", label: "As the config file sets it", description: "Uses the top-level ui.hidePoweredBy." },
  { value: "show", label: "Shown", description: "" },
  { value: "hide", label: "Hidden", description: "" },
]

export const emptySite: SiteFields = {
  key: "",
  hosts: "",
  allDashboards: false,
  dashboards: [],
  private: false,
  allowedGroups: "",
  publicOnly: false,
  emailSubscribers: false,
  maxSubscribers: "",
  title: "",
  description: "",
  logoUrl: "",
  logoDarkUrl: "",
  homeUrl: "",
  faviconUrl: "",
  footer: "",
  footerLinks: "",
  poweredBy: "inherit",
  customCss: "",
  repo: "",
  repoPath: "",
  repoBranch: "",
  repoPrBranch: "",
  repoApiUrl: "",
  repoToken: "",
}

// dashboards holds every dashboard's canonical ref.
export function siteToFields(s: Site, dashboards: Set<string>): SiteFields {
  const ui = s.ui ?? create(SiteUISchema)
  return {
    key: s.key,
    hosts: s.hosts.join("\n"),
    allDashboards: s.allDashboards,
    dashboards: canonicalRefs(s.key, s.dashboards, dashboards),
    private: s.private,
    allowedGroups: s.allowedGroups.join("\n"),
    publicOnly: s.publicOnly,
    emailSubscribers: s.subscribers?.email ?? false,
    maxSubscribers: s.subscribers?.max ? String(s.subscribers.max) : "",
    title: ui.title,
    description: ui.description,
    logoUrl: ui.logoUrl,
    logoDarkUrl: ui.logoDarkUrl,
    homeUrl: ui.homeUrl,
    faviconUrl: ui.faviconUrl,
    footer: ui.footer,
    footerLinks: linksToText(ui.footerLinks),
    poweredBy: ui.hidePoweredBy === undefined ? "inherit" : ui.hidePoweredBy ? "hide" : "show",
    customCss: ui.customCss,
    repo: s.gitops?.repo ?? "",
    repoPath: s.gitops?.path ?? "",
    repoBranch: s.gitops?.branch ?? "",
    repoPrBranch: s.gitops?.prBranch ?? "",
    repoApiUrl: s.gitops?.apiUrl ?? "",
    repoToken: s.gitops?.token ?? "",
  }
}

export function fieldsToSite(f: SiteFields): Site {
  return create(SiteSchema, {
    key: f.key.trim(),
    hosts: lines(f.hosts),
    allDashboards: f.allDashboards,
    dashboards: f.allDashboards ? [] : f.dashboards,
    private: f.private,
    allowedGroups: f.private ? lines(f.allowedGroups) : [],
    publicOnly: !f.private && f.publicOnly,
    subscribers: create(SiteSubscribersSchema, {
      email: subscribersShown(f),
      max: subscribersShown(f) ? Number(f.maxSubscribers.trim() || 0) : 0,
    }),
    ui: create(SiteUISchema, {
      title: f.title.trim(),
      description: f.description.trim(),
      logoUrl: f.logoUrl.trim(),
      logoDarkUrl: f.logoDarkUrl.trim(),
      homeUrl: f.homeUrl.trim(),
      faviconUrl: f.faviconUrl.trim(),
      footer: f.footer.trim(),
      footerLinks: parseLinks(f.footerLinks, "Footer links"),
      hidePoweredBy: f.poweredBy === "inherit" ? undefined : f.poweredBy === "hide",
      customCss: f.customCss.trim(),
    }),
    gitops:
      f.repo.trim() === ""
        ? undefined
        : create(SiteGitOpsSchema, {
            repo: f.repo.trim(),
            path: f.repoPath.trim(),
            branch: f.repoBranch.trim(),
            prBranch: f.repoPrBranch.trim(),
            apiUrl: f.repoApiUrl.trim(),
            token: f.repoToken.trim(),
          }),
  })
}
