import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { adminClient } from "@/lib/api"
import { configBase, endpointHref, requireEditor } from "@/lib/editor"
import { emptyEndpoint } from "@/lib/endpoint-form"
import { EndpointForm } from "../../EndpointForm"
import { NotEditor } from "../../NotEditor"

export default function Page() {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <NewEndpoint />
    </Suspense>
  )
}

async function NewEndpoint() {
  const base = configBase()
  const viewer = await requireEditor(endpointHref(base, "new"))
  if (!viewer) return <NotEditor />
  const { targets } = await adminClient(viewer).listAlertTargets({})
  return (
    <div className="seer-config grid max-w-3xl gap-6">
      <h1 className="text-2xl font-semibold">New endpoint</h1>
      <EndpointForm initial={emptyEndpoint} targets={targets.map((t) => t.key)} cancelHref={base} />
    </div>
  )
}
