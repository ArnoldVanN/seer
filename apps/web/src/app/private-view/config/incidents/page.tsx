import Link from "next/link"
import { Suspense } from "react"
import { DashboardSkeleton, EmptyState } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { adminClient, incidentClient } from "@/lib/api"
import { toIncident } from "@/lib/convert"
import { configBase, editIncidentHref, incidentsHref, newIncidentHref, requireEditor } from "@/lib/editor"
import { isOpen, statusLabel } from "@/lib/incidents"
import { ConfigNav } from "../ConfigNav"
import { NotEditor } from "../NotEditor"
import { IncidentTable } from "./IncidentTable"

export default function Page(props: PageProps<"/private-view/config/incidents">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <Incidents {...props} />
    </Suspense>
  )
}

const PAGE_SIZE = 50

async function Incidents({ searchParams }: PageProps<"/private-view/config/incidents">) {
  const base = configBase()
  const viewer = await requireEditor(incidentsHref(base))
  if (!viewer) return <NotEditor />
  const q = await searchParams
  const pageToken = typeof q.page === "string" ? q.page : ""
  const [{ incidents, nextPageToken }, { sites }] = await Promise.all([
    incidentClient(viewer).listIncidents({ pageSize: PAGE_SIZE, pageToken }),
    adminClient(viewer).listSites({}),
  ])
  const now = new Date().getTime()
  const deleted = typeof q.deleted === "string" ? q.deleted : null

  return (
    <div className="argus-config grid gap-6">
      <ConfigNav base={base} active="incidents" />
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold">Incidents</h1>
          <p className="text-sm text-muted-foreground">
            Incidents and announcements posted on a site&apos;s status pages, with a timeline of status updates. They
            stay in the site&apos;s incident history once resolved or ended.
          </p>
        </div>
        <Button asChild className="argus-button">
          <Link href={newIncidentHref(base)}>New incident</Link>
        </Button>
      </div>
      {deleted && (
        <Alert>
          <AlertDescription>Deleted {deleted}.</AlertDescription>
        </Alert>
      )}
      {incidents.length === 0 ? (
        <EmptyState>{pageToken ? "No older incidents." : "No incidents."}</EmptyState>
      ) : (
        <IncidentTable
          showSite={sites.length > 1}
          rows={incidents.map((pb) => {
            const i = toIncident(pb)
            return {
              id: i.id,
              title: i.title,
              href: editIncidentHref(base, i.id),
              kind: i.kind === "announcement" ? "Announcement" : "Incident",
              status: statusLabel(i.kind, i.status) || "Open",
              state: !isOpen(i, now) ? "Closed" : Date.parse(i.startedAt) > now ? "Scheduled" : "Open",
              site: pb.site,
              startedAt: i.startedAt,
              updatedAt: i.updates[0]?.postedAt ?? i.startedAt,
            }
          })}
        />
      )}
      {(nextPageToken || pageToken) && (
        <nav className="flex gap-2" aria-label="Pages">
          {pageToken && (
            <Button asChild variant="outline" size="sm">
              <Link href={incidentsHref(base)}>Newest</Link>
            </Button>
          )}
          {nextPageToken && (
            <Button asChild variant="outline" size="sm">
              <Link href={`${incidentsHref(base)}?page=${encodeURIComponent(nextPageToken)}`}>Older</Link>
            </Button>
          )}
        </nav>
      )}
    </div>
  )
}
