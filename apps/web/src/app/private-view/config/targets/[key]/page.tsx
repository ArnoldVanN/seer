import { Code, ConnectError } from "@connectrpc/connect"
import { LockIcon } from "lucide-react"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Source } from "@seer/protos/admin"
import { adminClient } from "@/lib/api"
import { configBase, freshFormKey, requireEditor, targetHref, targetsHref } from "@/lib/editor"
import { targetToFields } from "@/lib/target-form"
import { NotEditor } from "../../NotEditor"
import { siteKeys } from "../../sites/options"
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
  const api = adminClient(viewer)
  const [{ target, urlHost, source }, { sites }] = await Promise.all([
    api.getAlertTarget({ key }).catch((err) => {
      if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
      throw err
    }),
    api.listSites({}),
  ])
  if (!target) notFound()
  const fromConfig = source !== Source.API
  return (
    <div className="seer-config grid max-w-3xl gap-6">
      <h1 className="text-2xl font-semibold">{key}</h1>
      {fromConfig && (
        <Alert variant="destructive">
          <LockIcon />
          <AlertDescription>This target is defined in the config file. Edit it there.</AlertDescription>
        </Alert>
      )}
      <TargetForm
        key={freshFormKey()}
        initial={targetToFields(target)}
        existing
        readOnly={fromConfig}
        sites={siteKeys(sites)}
        urlHost={urlHost}
        cancelHref={targetsHref(base)}
      />
      {!fromConfig && <DeleteTarget targetKey={key} />}
    </div>
  )
}
