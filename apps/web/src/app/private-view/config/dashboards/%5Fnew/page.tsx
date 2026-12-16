import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { adminClient } from "@/lib/api"
import { emptyDashboard } from "@/lib/dashboard-form"
import { configBase, dashboardsHref, newDashboardHref, requireEditor } from "@/lib/editor"
import { NotEditor } from "../../NotEditor"
import { DashboardForm } from "../DashboardForm"
import { groupsBySite } from "../groups"

export default function Page() {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <NewDashboard />
    </Suspense>
  )
}

async function NewDashboard() {
  const base = configBase()
  const viewer = await requireEditor(newDashboardHref(base))
  if (!viewer) return <NotEditor />
  const { endpoints } = await adminClient(viewer).listEndpoints({})
  return (
    <div className="seer-config grid max-w-3xl gap-6">
      <h1 className="text-2xl font-semibold">New dashboard</h1>
      <DashboardForm initial={emptyDashboard} groupsBySite={groupsBySite(endpoints)} cancelHref={dashboardsHref(base)} />
    </div>
  )
}
