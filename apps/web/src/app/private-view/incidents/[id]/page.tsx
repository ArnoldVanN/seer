import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { IncidentDetail } from "@/components/IncidentDetail"
import { getPrivateIncident } from "@/lib/data"
import { incidentHref } from "@/lib/incidents"
import { privateBase } from "@/lib/routing"
import { requireViewer } from "@/lib/session"

export default function Page(props: PageProps<"/private-view/incidents/[id]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <PrivateIncident {...props} />
    </Suspense>
  )
}

async function PrivateIncident({ params }: PageProps<"/private-view/incidents/[id]">) {
  const { id } = await params
  const base = privateBase()
  const viewer = await requireViewer(incidentHref(base, id))
  const incident = await getPrivateIncident(viewer, id)
  return <IncidentDetail incident={incident} linkBase={base} />
}
