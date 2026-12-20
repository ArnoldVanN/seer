import { connection } from "next/server"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { IncidentDetail } from "@/components/IncidentDetail"
import { getPublicIncident } from "@/lib/data"

export default function Page(props: PageProps<"/incidents/[id]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <PublicIncident {...props} />
    </Suspense>
  )
}

async function PublicIncident({ params }: PageProps<"/incidents/[id]">) {
  await connection()
  const incident = await getPublicIncident((await params).id)
  return <IncidentDetail incident={incident} linkBase="" />
}
