import { Code, ConnectError } from "@connectrpc/connect"
import { LockIcon } from "lucide-react"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Source } from "@seer/protos/admin"
import { adminClient } from "@/lib/api"
import { dashboardToFields } from "@/lib/dashboard-form"
import { configBase, dashboardHref, dashboardsHref, requireEditor } from "@/lib/editor"
import { NotEditor } from "../../NotEditor"
import { DashboardForm } from "../DashboardForm"
import { DeleteDashboard } from "../DeleteDashboard"
import { groupsBySite } from "../groups"

export default function Page(props: PageProps<"/private-view/config/dashboards/[key]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <EditDashboard {...props} />
    </Suspense>
  )
}

async function EditDashboard({ params }: PageProps<"/private-view/config/dashboards/[key]">) {
  const { key } = await params
  const base = configBase()
  const viewer = await requireEditor(dashboardHref(base, key))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [got, { endpoints }] = await Promise.all([
    api.getDashboard({ key }).catch((err) => {
      if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
      throw err
    }),
    api.listEndpoints({}),
  ])
  if (!got.dashboard) notFound()
  const fromConfig = got.source !== Source.API
  return (
    <div className="seer-config grid max-w-3xl gap-6">
      <h1 className="text-2xl font-semibold">{got.dashboard.title || key}</h1>
      {fromConfig && (
        <Alert variant="destructive">
          <LockIcon />
          <AlertDescription>This dashboard is defined in the config file. Edit it there.</AlertDescription>
        </Alert>
      )}
      <DashboardForm
        initial={dashboardToFields(got.dashboard)}
        existing
        readOnly={fromConfig}
        groupsBySite={groupsBySite(endpoints)}
        cancelHref={dashboardsHref(base)}
      />
      {!fromConfig && <DeleteDashboard dashboardKey={key} />}
    </div>
  )
}
