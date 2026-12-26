import Link from "next/link"
import { Suspense } from "react"
import { DashboardSkeleton, EmptyState } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Visibility } from "@argus/protos/common"
import { adminClient } from "@/lib/api"
import { refOf } from "@/lib/refs"
import {
  configBase,
  dashboardHref,
  dashboardsHref,
  gitMode,
  newDashboardHref,
  proposedNotice,
  requireEditor,
} from "@/lib/editor"
import { rowOrigin } from "@/lib/row-origin"
import { ConfigNav } from "../ConfigNav"
import { GitBanner } from "../GitBanner"
import { NotEditor } from "../NotEditor"
import { DashboardTable } from "./DashboardTable"

export default function Page(props: PageProps<"/private-view/config/dashboards">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <Dashboards {...props} />
    </Suspense>
  )
}

async function Dashboards({ searchParams }: PageProps<"/private-view/config/dashboards">) {
  const base = configBase()
  const viewer = await requireEditor(dashboardsHref(base))
  if (!viewer) return <NotEditor />
  const [{ dashboards }, git] = await Promise.all([adminClient(viewer).listDashboards({}), gitMode(viewer)])
  const notice = noticeFor(await searchParams)

  return (
    <div className="argus-config grid gap-6">
      <ConfigNav base={base} active="dashboards" />
      <GitBanner git={git} />
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold">Dashboards</h1>
          <p className="text-sm text-muted-foreground">
            Dashboards you add here are {git ? `added to ${git.repo}` : "stored in the database"}, next to the config
            file&apos;s. Those from the config file can only be edited there. If you use sites, a dashboard is shown on
            the site it belongs to and on every site that lists it.
          </p>
        </div>
        <Button asChild className="argus-button">
          <Link href={newDashboardHref(base)}>New dashboard</Link>
        </Button>
      </div>
      {notice && (
        <Alert>
          <AlertDescription>{notice}</AlertDescription>
        </Alert>
      )}
      {dashboards.length === 0 ? (
        <EmptyState>No dashboards yet. Without any, one public dashboard shows every endpoint.</EmptyState>
      ) : (
        <DashboardTable
          rows={dashboards.map((d) => ({
            key: d.key,
            href: dashboardHref(base, refOf(d.site, d.key)),
            title: d.name,
            site: d.site,
            visibility: d.visibility === Visibility.PRIVATE ? "Private" : "Public",
            unlisted: d.unlisted,
            origin: rowOrigin(d.source, d.repo),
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
  if (saved) return `Saved ${saved}. Public pages show the change within half a minute.`
  const deleted = one(q.deleted)
  if (deleted) return `Deleted ${deleted}.`
  return null
}
