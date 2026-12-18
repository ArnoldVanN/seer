import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { adminClient } from "@/lib/api"
import { configBase, freshFormKey, gitMode, maintenanceHref, newWindowHref, requireEditor } from "@/lib/editor"
import { emptyMaintenance } from "@/lib/maintenance-form"
import { templateOption } from "@/lib/template-form"
import { endpointOptions } from "../../dashboards/endpoint-options"
import { GitModeProvider } from "../../git-mode"
import { NotEditor } from "../../NotEditor"
import { siteKeys } from "../../sites/options"
import { MaintenanceForm } from "../MaintenanceForm"

export default function Page() {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <NewWindow />
    </Suspense>
  )
}

async function NewWindow() {
  const base = configBase()
  const viewer = await requireEditor(newWindowHref(base))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [{ endpoints }, { sites }, { templates }, git] = await Promise.all([
    api.listEndpoints({}),
    api.listSites({}),
    api.listCheckTemplates({}),
    gitMode(viewer),
  ])
  return (
    <GitModeProvider git={git}>
      <div className="seer-config grid max-w-3xl gap-6">
        <h1 className="text-2xl font-semibold">New maintenance window</h1>
        <MaintenanceForm
          propose={git !== null}
          key={freshFormKey()}
          initial={emptyMaintenance}
          endpoints={endpointOptions(endpoints)}
          sites={siteKeys(sites)}
          templates={templates.map(templateOption)}
          cancelHref={maintenanceHref(base)}
        />
      </div>
    </GitModeProvider>
  )
}
