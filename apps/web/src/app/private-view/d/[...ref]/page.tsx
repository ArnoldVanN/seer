import { redirect } from "next/navigation"
import { Suspense } from "react"
import { DashboardPage, DashboardSkeleton } from "@/components/DashboardPage"
import { getPrivateDashboard } from "@/lib/data"
import { privateBase } from "@/lib/routing"
import { requireViewer } from "@/lib/session"
import { parseRange } from "@/lib/types"
import { privateView } from "@/lib/views"
import { refFromSegments, refPath } from "@/lib/refs"

export default function Page(props: PageProps<"/private-view/d/[...ref]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <PrivateDashboard {...props} />
    </Suspense>
  )
}

async function PrivateDashboard({ params, searchParams }: PageProps<"/private-view/d/[...ref]">) {
  const key = refFromSegments((await params).ref)
  const base = privateBase()
  const viewer = await requireViewer(`${base}/d/${key}`)
  const range = parseRange((await searchParams).range)
  const [{ dashboards, canSwitch }, dashboard] = await Promise.all([
    privateView(viewer),
    getPrivateDashboard(viewer, key, range),
  ])
  // A public dashboard belongs to the public view, so old links to it under
  // the prefix keep working.
  if (canSwitch && dashboard.visibility === "public") {
    redirect(`/d/${refPath(key)}${range ? `?range=${range}` : ""}`)
  }
  return (
    <DashboardPage
      dashboard={dashboard}
      dashboards={dashboards}
      pickedRange={range}
      scope="private"
      linkBase={base}
      pagePath={`${base}/d/${key}`}
      view={canSwitch ? "private" : null}
    />
  )
}
