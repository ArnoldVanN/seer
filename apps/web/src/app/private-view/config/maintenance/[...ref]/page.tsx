import { Code, ConnectError } from "@connectrpc/connect"
import { GitBranchIcon, LockIcon } from "lucide-react"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { adminClient } from "@/lib/api"
import { configBase, freshFormKey, gitRepos, maintenanceHref, requireEditor, windowHref } from "@/lib/editor"
import { parseRef, refOf, refSet } from "@/lib/refs"
import { rowOrigin } from "@/lib/row-origin"
import { maintenanceToFields } from "@/lib/maintenance-form"
import { templateOption } from "@/lib/template-form"
import { endpointOptions } from "../../dashboards/endpoint-options"
import { GitModeProvider } from "../../git-mode"
import { NotEditor } from "../../NotEditor"
import { siteKeys } from "../../sites/options"
import { DeleteWindow } from "../DeleteWindow"
import { MaintenanceForm } from "../MaintenanceForm"

export default function Page(props: PageProps<"/private-view/config/maintenance/[...ref]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <EditWindow {...props} />
    </Suspense>
  )
}

async function EditWindow({ params }: PageProps<"/private-view/config/maintenance/[...ref]">) {
  const { site, key } = parseRef((await params).ref) ?? notFound()
  const base = configBase()
  const viewer = await requireEditor(windowHref(base, refOf(site, key)))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [got, { endpoints }, { sites }, { templates }, repos] = await Promise.all([
    api.getMaintenanceWindow({ site, key }).catch((err) => {
      if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
      throw err
    }),
    api.listEndpoints({}),
    api.listSites({}),
    api.listCheckTemplates({}),
    gitRepos(viewer),
  ])
  if (!got.window) notFound()
  const origin = rowOrigin(got.source, got.repo)
  const fromConfig = origin === "config"
  return (
    <GitModeProvider repos={repos}>
      <div className="argus-config grid max-w-3xl gap-6">
        <h1 className="text-2xl font-semibold wrap-anywhere">{got.window.title || key}</h1>
        {fromConfig && (
          <Alert variant="destructive">
            <LockIcon />
            <AlertDescription>This window is defined in the config file. Edit it there.</AlertDescription>
          </Alert>
        )}
        {origin === "repo" && (
          <Alert>
            <GitBranchIcon />
            <AlertDescription>This window is defined in {got.repo}.</AlertDescription>
          </Alert>
        )}
        <MaintenanceForm
          key={freshFormKey()}
          initial={maintenanceToFields(got.window, refSet(endpoints))}
          existing
          readOnly={fromConfig}
          propose={origin === "repo"}
          repo={got.repo}
          endpoints={endpointOptions(endpoints)}
          sites={siteKeys(sites)}
          templates={templates.map(templateOption)}
          cancelHref={maintenanceHref(base)}
        />
        {!fromConfig && <DeleteWindow site={site} windowKey={key} propose={origin === "repo"} />}
      </div>
    </GitModeProvider>
  )
}
