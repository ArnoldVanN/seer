import Link from "next/link"
import { connection } from "next/server"
import { type NavItem, SiteNav } from "@/components/SiteNav"
import { currentSite } from "@/lib/data"
import { CONFIG_SECTIONS, configBase } from "@/lib/editor"
import { canEditConfig, canManageUsers, Role, roleLabel } from "@/lib/roles"
import { privateBase } from "@/lib/routing"
import { getViewer, type Viewer } from "@/lib/session"
import type { SiteView } from "@/lib/types"

const headerClass = "argus-header mx-auto flex max-w-page flex-wrap items-center justify-between gap-4 px-4 pt-7 pb-5"

export async function SiteHeader() {
  await connection()
  const [site, viewer] = await Promise.all([currentSite().catch(() => null), getViewer().catch(() => null)])
  const brand = (
    <>
      {site?.logo && <Logo {...site.logo} />}
      <span className="argus-title text-xl font-semibold">{site?.title ?? "Status"}</span>
    </>
  )
  const brandClass = "argus-brand flex items-center gap-2.5 text-foreground"
  return (
    <header className={headerClass}>
      {/* With ui.homeUrl the brand leads back to the main site, like Gatus' ui.link. */}
      {site?.homeUrl ? (
        <a href={site.homeUrl} className={brandClass}>
          {brand}
        </a>
      ) : (
        <Link href="/" className={brandClass}>
          {brand}
        </Link>
      )}
      {/* A public-only host returns 404 for every link in the nav, sign-out included. */}
      {viewer && !site?.publicOnly && <SiteNav {...navFor(site, viewer)} />}
    </header>
  )
}

function navFor(site: SiteView | null, viewer: Viewer) {
  const prefix = privateBase()
  // Both views count as Dashboards. The view switch on the page moves between
  // them, and a private site has only the private view.
  const links: NavItem[] = [
    {
      label: "Dashboards",
      href: site?.private ? prefix : "/",
      exact: ["/", prefix],
      under: ["/d", "/e", `${prefix}/d`, `${prefix}/e`],
    },
  ]

  const base = configBase()
  const config: NavItem[] = canEditConfig(viewer.role)
    ? CONFIG_SECTIONS.map((c) => {
        const href = c.href(base)
        return { label: c.label, href, exact: [href], under: [`${base}/${c.id}`] }
      })
    : []
  const users = `${prefix}/users`
  const audit = `${prefix}/audit`
  const admin: NavItem[] = canManageUsers(viewer.role)
    ? [
        { label: "Users", href: users, exact: [], under: [users] },
        { label: "Audit log", href: audit, exact: [], under: [audit] },
      ]
    : []

  return {
    links,
    config,
    admin,
    account: { name: viewer.name, role: viewer.role === Role.NONE ? "" : roleLabel(viewer.role) },
  }
}

export function SiteHeaderFallback() {
  return (
    <header className={headerClass}>
      <span className="argus-brand h-7" />
    </header>
  )
}

// Both variants are rendered and CSS shows the one for the current scheme,
// so there's no flash or hydration mismatch. With one logo, only one img.
function Logo({ light, dark }: { light: string; dark: string }) {
  /* eslint-disable @next/next/no-img-element -- any URL from config; next/image would need its host allowlisted */
  if (light === dark) return <img src={light} alt="" className="argus-logo h-8 w-auto" />
  return (
    <>
      <img src={light} alt="" className="argus-logo h-8 w-auto dark:hidden" data-scheme="light" />
      <img src={dark} alt="" className="argus-logo hidden h-8 w-auto dark:block" data-scheme="dark" />
    </>
  )
  /* eslint-enable @next/next/no-img-element */
}
