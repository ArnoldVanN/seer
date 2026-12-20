import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { IncidentHistory } from "@/components/IncidentHistory"
import { listPrivateIncidents } from "@/lib/data"
import { historyHref } from "@/lib/incidents"
import { privateBase } from "@/lib/routing"
import { requireViewer } from "@/lib/session"

export default function Page(props: PageProps<"/private-view/incidents">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <PrivateHistory {...props} />
    </Suspense>
  )
}

async function PrivateHistory({ searchParams }: PageProps<"/private-view/incidents">) {
  const base = privateBase()
  const viewer = await requireViewer(historyHref(base))
  const { page } = await searchParams
  const token = typeof page === "string" ? page : ""
  const { incidents, nextPageToken } = await listPrivateIncidents(viewer, token)
  return <IncidentHistory incidents={incidents} nextPageToken={nextPageToken} linkBase={base} paged={token !== ""} />
}
