import { redirect } from "next/navigation"
import { Suspense } from "react"
import { DashboardPage, DashboardSkeleton, EmptyState } from "@/components/DashboardPage"
import { getPrivateDashboard } from "@/lib/data"
import { privateBase } from "@/lib/routing"
import { requireViewer } from "@/lib/session"
import { parseRange } from "@/lib/types"
import { privateView } from "@/lib/views"

// Reached only through the proxy.ts rewrite from the private prefix.
export default function Page(props: PageProps<"/private-view">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <PrivateHome {...props} />
    </Suspense>
  )
}

async function PrivateHome({ searchParams }: PageProps<"/private-view">) {
  const base = privateBase()
  const viewer = await requireViewer(base)
  const range = parseRange((await searchParams).range)
  const { dashboards, canSwitch } = await privateView(viewer)
  const first = dashboards[0]
  if (!first) {
    // The public view still has the public dashboards.
    if (canSwitch) redirect("/")
    return <EmptyState>You don&apos;t have access to any dashboards.</EmptyState>
  }
  const dashboard = await getPrivateDashboard(viewer, first.key, range)
  return (
    <DashboardPage
      dashboard={dashboard}
      dashboards={dashboards}
      pickedRange={range}
      scope="private"
      linkBase={base}
      pagePath={base}
      view={canSwitch ? "private" : null}
    />
  )
}
