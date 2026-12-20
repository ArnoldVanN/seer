import { connection } from "next/server"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { IncidentHistory } from "@/components/IncidentHistory"
import { listPublicIncidents } from "@/lib/data"

export default function Page(props: PageProps<"/incidents">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <PublicHistory {...props} />
    </Suspense>
  )
}

async function PublicHistory({ searchParams }: PageProps<"/incidents">) {
  await connection()
  const { page } = await searchParams
  const token = typeof page === "string" ? page : ""
  const { incidents, nextPageToken } = await listPublicIncidents(token)
  return <IncidentHistory incidents={incidents} nextPageToken={nextPageToken} linkBase="" paged={token !== ""} />
}
