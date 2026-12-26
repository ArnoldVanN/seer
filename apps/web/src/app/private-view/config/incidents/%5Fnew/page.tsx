import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { adminClient } from "@/lib/api"
import { configBase, freshFormKey, incidentsHref, newIncidentHref, requireEditor } from "@/lib/editor"
import { emptyIncident } from "@/lib/incident-form"
import { endpointOptions } from "../../dashboards/endpoint-options"
import { NotEditor } from "../../NotEditor"
import { NewIncidentForm } from "../NewIncidentForm"
import { siteOptions } from "../siteOptions"

export default function Page() {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <NewIncident />
    </Suspense>
  )
}

async function NewIncident() {
  const base = configBase()
  const viewer = await requireEditor(newIncidentHref(base))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [{ endpoints }, { sites }] = await Promise.all([api.listEndpoints({}), api.listSites({})])
  return (
    <div className="argus-config grid max-w-3xl gap-6">
      <h1 className="text-2xl font-semibold">New incident</h1>
      <NewIncidentForm
        key={freshFormKey()}
        initial={emptyIncident(sites[0]?.key ?? "")}
        sites={siteOptions(sites)}
        endpoints={endpointOptions(endpoints.filter((e) => e.enabled))}
        cancelHref={incidentsHref(base)}
      />
    </div>
  )
}
