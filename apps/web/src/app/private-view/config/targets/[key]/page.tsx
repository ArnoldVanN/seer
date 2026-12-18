import { Code, ConnectError } from "@connectrpc/connect"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { adminClient } from "@/lib/api"
import { configBase, freshFormKey, requireEditor, targetHref, targetsHref } from "@/lib/editor"
import { targetToFields } from "@/lib/target-form"
import { NotEditor } from "../../NotEditor"
import { DeleteTarget } from "../DeleteTarget"
import { TargetForm } from "../TargetForm"

export default function Page(props: PageProps<"/private-view/config/targets/[key]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <EditTarget {...props} />
    </Suspense>
  )
}

async function EditTarget({ params }: PageProps<"/private-view/config/targets/[key]">) {
  const { key } = await params
  const base = configBase()
  const viewer = await requireEditor(targetHref(base, key))
  if (!viewer) return <NotEditor />
  const { target, urlHost } = await adminClient(viewer)
    .getAlertTarget({ key })
    .catch((err) => {
      if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
      throw err
    })
  if (!target) notFound()
  return (
    <div className="seer-config grid max-w-3xl gap-6">
      <h1 className="text-2xl font-semibold">{key}</h1>
      <TargetForm
        key={freshFormKey()}
        initial={targetToFields(target)}
        existing
        urlHost={urlHost}
        cancelHref={targetsHref(base)}
      />
      <DeleteTarget targetKey={key} />
    </div>
  )
}
