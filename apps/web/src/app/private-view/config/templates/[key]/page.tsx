import { Code, ConnectError } from "@connectrpc/connect"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { adminClient } from "@/lib/api"
import { configBase, freshFormKey, requireEditor, templateHref, templatesHref } from "@/lib/editor"
import { templateOption } from "@/lib/template-form"
import { targetOptions } from "@/lib/endpoint-form"
import { EndpointForm } from "../../EndpointForm"
import { NotEditor } from "../../NotEditor"
import { DeleteTemplate } from "../DeleteTemplate"

export default function Page(props: PageProps<"/private-view/config/templates/[key]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <EditTemplate {...props} />
    </Suspense>
  )
}

async function EditTemplate({ params }: PageProps<"/private-view/config/templates/[key]">) {
  const { key } = await params
  const base = configBase()
  const viewer = await requireEditor(templateHref(base, key))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [{ template }, { targets }] = await Promise.all([
    api.getCheckTemplate({ key }).catch((err) => {
      if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
      throw err
    }),
    api.listAlertTargets({}),
  ])
  if (!template) notFound()
  return (
    <div className="argus-config grid max-w-3xl gap-6">
      <h1 className="text-2xl font-semibold wrap-anywhere">{template.name || key}</h1>
      <EndpointForm
        key={freshFormKey()}
        initial={templateOption(template).fields}
        existing
        template
        targets={targetOptions(targets)}
        sites={[]}
        cancelHref={templatesHref(base)}
      />
      <DeleteTemplate templateKey={key} />
    </div>
  )
}
