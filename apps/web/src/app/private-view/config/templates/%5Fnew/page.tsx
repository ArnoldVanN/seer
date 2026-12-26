import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { adminClient } from "@/lib/api"
import { configBase, freshFormKey, newTemplateHref, requireEditor, templatesHref } from "@/lib/editor"
import { emptyTemplate } from "@/lib/template-form"
import { targetOptions } from "@/lib/endpoint-form"
import { EndpointForm } from "../../EndpointForm"
import { NotEditor } from "../../NotEditor"

export default function Page() {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <NewTemplate />
    </Suspense>
  )
}

async function NewTemplate() {
  const base = configBase()
  const viewer = await requireEditor(newTemplateHref(base))
  if (!viewer) return <NotEditor />
  const { targets } = await adminClient(viewer).listAlertTargets({})
  return (
    <div className="argus-config grid max-w-3xl gap-6">
      <h1 className="text-2xl font-semibold">New check template</h1>
      <EndpointForm
        key={freshFormKey()}
        initial={emptyTemplate}
        template
        targets={targetOptions(targets)}
        sites={[]}
        cancelHref={templatesHref(base)}
      />
    </div>
  )
}
