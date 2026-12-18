import { Code, ConnectError } from "@connectrpc/connect"
import { LockIcon } from "lucide-react"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Source } from "@seer/protos/admin"
import { adminClient } from "@/lib/api"
import { configBase, freshFormKey, maintenanceHref, requireEditor, windowHref } from "@/lib/editor"
import { maintenanceToFields } from "@/lib/maintenance-form"
import { templateOption } from "@/lib/template-form"
import { endpointOptions } from "../../dashboards/endpoint-options"
import { NotEditor } from "../../NotEditor"
import { siteKeys } from "../../sites/options"
import { DeleteWindow } from "../DeleteWindow"
import { MaintenanceForm } from "../MaintenanceForm"

export default function Page(props: PageProps<"/private-view/config/maintenance/[key]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <EditWindow {...props} />
    </Suspense>
  )
}

async function EditWindow({ params }: PageProps<"/private-view/config/maintenance/[key]">) {
  const { key } = await params
  const base = configBase()
  const viewer = await requireEditor(windowHref(base, key))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [got, { endpoints }, { sites }, { templates }] = await Promise.all([
    api.getMaintenanceWindow({ key }).catch((err) => {
      if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
      throw err
    }),
    api.listEndpoints({}),
    api.listSites({}),
    api.listCheckTemplates({}),
  ])
  if (!got.window) notFound()
  const fromConfig = got.source !== Source.API
  return (
    <div className="seer-config grid max-w-3xl gap-6">
      <h1 className="text-2xl font-semibold">{got.window.title || key}</h1>
      {fromConfig && (
        <Alert variant="destructive">
          <LockIcon />
          <AlertDescription>This window is defined in the config file. Edit it there.</AlertDescription>
        </Alert>
      )}
      <MaintenanceForm
        key={freshFormKey()}
        initial={maintenanceToFields(got.window)}
        existing
        readOnly={fromConfig}
        endpoints={endpointOptions(endpoints)}
        sites={siteKeys(sites)}
        templates={templates.map(templateOption)}
        cancelHref={maintenanceHref(base)}
      />
      {!fromConfig && <DeleteWindow windowKey={key} />}
    </div>
  )
}
