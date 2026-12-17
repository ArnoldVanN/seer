import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { adminClient } from "@/lib/api"
import { configBase, freshFormKey, newEndpointHref, requireEditor } from "@/lib/editor"
import { emptyEndpoint } from "@/lib/endpoint-form"
import { EndpointForm } from "../../EndpointForm"
import { NotEditor } from "../../NotEditor"
import { siteKeys } from "../../sites/options"

export default function Page() {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <NewEndpoint />
    </Suspense>
  )
}

async function NewEndpoint() {
  const base = configBase()
  const viewer = await requireEditor(newEndpointHref(base))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [{ targets }, { sites }] = await Promise.all([api.listAlertTargets({}), api.listSites({})])
  return (
    <div className="seer-config grid max-w-3xl gap-6">
      <h1 className="text-2xl font-semibold">New endpoint</h1>
      <EndpointForm key={freshFormKey()}
        initial={emptyEndpoint}
        targets={targets.map((t) => t.key)}
        sites={siteKeys(sites)}
        cancelHref={base}
      />
    </div>
  )
}
