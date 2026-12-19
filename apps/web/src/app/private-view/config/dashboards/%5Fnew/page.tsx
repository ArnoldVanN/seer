import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { adminClient } from "@/lib/api"
import { emptyDashboard } from "@/lib/dashboard-form"
import { templateOption } from "@/lib/template-form"
import { configBase, dashboardsHref, freshFormKey, gitMode, newDashboardHref, requireEditor } from "@/lib/editor"
import { GitModeProvider } from "../../git-mode"
import { NotEditor } from "../../NotEditor"
import { DashboardForm } from "../DashboardForm"
import { endpointOptions } from "../endpoint-options"
import { siteKeys } from "../../sites/options"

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
        <h1 className="text-2xl font-semibold">New dashboard</h1>
        <DashboardForm
          key={freshFormKey()}
          propose={git !== null}
          initial={emptyDashboard}
          endpoints={endpointOptions(endpoints)}
          sites={siteKeys(sites)}
          templates={templates.map(templateOption)}
          cancelHref={dashboardsHref(base)}
        />
      </div>
    </GitModeProvider>
  )
}
