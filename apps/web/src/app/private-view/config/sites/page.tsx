import Link from "next/link"
import { Suspense } from "react"
import { DashboardSkeleton, EmptyState } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { adminClient } from "@/lib/api"
import { configBase, gitMode, newSiteHref, proposedNotice, requireEditor, siteHref, sitesHref } from "@/lib/editor"
import { rowOrigin } from "@/lib/row-origin"
import { ConfigNav } from "../ConfigNav"
import { GitBanner } from "../GitBanner"
import { NotEditor } from "../NotEditor"
import { SiteTable } from "./SiteTable"

export default function Page(props: PageProps<"/private-view/config/sites">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <Sites {...props} />
    </Suspense>
  )
}

async function Sites({ searchParams }: PageProps<"/private-view/config/sites">) {
  const base = configBase()
  const viewer = await requireEditor(sitesHref(base))
  if (!viewer) return <NotEditor />
  // The implicit site isn't one anybody defined, and it can't be edited.
  const [{ sites: all }, git] = await Promise.all([adminClient(viewer).listSites({}), gitMode(viewer)])
  const sites = all.filter((s) => !s.implicit)
  const notice = noticeFor(await searchParams)

  return (
    <div className="argus-config grid gap-6">
      <ConfigNav base={base} active="sites" />
      <GitBanner git={git} />
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold">Sites</h1>
          <p className="text-sm text-muted-foreground">
            A site is a status page on its own hostnames, with its own branding and dashboards. Sites you add here are{" "}
            {git ? `added to ${git.repo}` : "stored in the database"} and come after the config file&apos;s, whose first
            site also answers every hostname no site lists. Those from the config file can only be edited there.
          </p>
        </div>
        <Button asChild className="argus-button">
          <Link href={newSiteHref(base)}>New site</Link>
        </Button>
      </div>
      {notice && (
        <Alert>
          <AlertDescription>{notice}</AlertDescription>
        </Alert>
      )}
      {sites.length === 0 ? (
        <EmptyState>
          No sites yet. Without any, one site answers every hostname and shows every top-level dashboard.
        </EmptyState>
      ) : (
        <SiteTable
          rows={sites.map((s) => ({
            key: s.key,
            href: siteHref(base, s.key),
            hosts: s.hosts,
            access: s.private ? "Private" : "Public",
            origin: rowOrigin(s.source, s.repo),
          }))}
        />
      )}
    </div>
  )
}

function noticeFor(q: Record<string, string | string[] | undefined>): string | null {
  const proposed = proposedNotice(q)
  if (proposed) return proposed
  const one = (v: string | string[] | undefined) => (typeof v === "string" ? v : null)
  const saved = one(q.saved)
  if (saved) return `Saved ${saved}. Pages show the change within a minute.`
  const deleted = one(q.deleted)
  if (deleted) return `Deleted ${deleted}.`
  return null
}
