import { connection } from "next/server"
import { Suspense } from "react"
import { DashboardPage, DashboardSkeleton } from "@/components/DashboardPage"
import { getPublicDashboard, listPublicDashboards } from "@/lib/data"
import { parseRange } from "@/lib/types"
import { publicViewSwitch } from "@/lib/views"
import { refFromSegments } from "@/lib/refs"

export default function Page(props: PageProps<"/d/[...ref]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <PublicDashboard {...props} />
    </Suspense>
  )
}

async function PublicDashboard({ params, searchParams }: PageProps<"/d/[...ref]">) {
  await connection()
  const key = refFromSegments((await params).ref)
  const range = parseRange((await searchParams).range)
  const [dashboards, dashboard, view] = await Promise.all([
    listPublicDashboards(),
    getPublicDashboard(key, range),
    publicViewSwitch(),
  ])
  return (
    <DashboardPage
      dashboard={dashboard}
      dashboards={dashboards}
      pickedRange={range}
      scope="public"
      linkBase=""
      pagePath={`/d/${key}`}
      view={view}
    />
  )
}
