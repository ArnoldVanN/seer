import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { adminClient } from "@/lib/api"
import { configBase, freshFormKey, gitMode, newEndpointHref, requireEditor, secretsEnabled } from "@/lib/editor"
import { emptyEndpoint, targetOptions } from "@/lib/endpoint-form"
import { templateOption } from "@/lib/template-form"
import { EndpointForm } from "../../EndpointForm"
import { GitModeProvider } from "../../git-mode"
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
  const [{ targets }, { sites }, { templates }, git, secrets] = await Promise.all([
    api.listAlertTargets({}),
    api.listSites({}),
    api.listCheckTemplates({}),
    gitMode(viewer),
    secretsEnabled(viewer),
  ])
  return (
    <GitModeProvider git={git}>
      <div className="seer-config grid max-w-3xl gap-6">
        <h1 className="text-2xl font-semibold">New endpoint</h1>
        <EndpointForm
          key={freshFormKey()}
          propose={git !== null}
          secrets={secrets}
          initial={emptyEndpoint}
          targets={targetOptions(targets)}
          sites={siteKeys(sites)}
          templates={templates.map(templateOption)}
          cancelHref={base}
        />
      </div>
    </GitModeProvider>
  )
}
