import { Code, ConnectError } from "@connectrpc/connect"
import { GitBranchIcon, LockIcon } from "lucide-react"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { adminClient } from "@/lib/api"
import { dashboardToFields } from "@/lib/dashboard-form"
import { templateOption } from "@/lib/template-form"
import { configBase, dashboardHref, dashboardsHref, freshFormKey, gitRepos, requireEditor } from "@/lib/editor"
import { parseRef, refOf, refSet } from "@/lib/refs"
import { rowOrigin } from "@/lib/row-origin"
import { GitModeProvider } from "../../git-mode"
import { NotEditor } from "../../NotEditor"
import { DashboardForm } from "../DashboardForm"
import { DeleteDashboard } from "../DeleteDashboard"
import { endpointOptions } from "../endpoint-options"
import { siteKeys } from "../../sites/options"

export default function Page(props: PageProps<"/private-view/config/dashboards/[...ref]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <EditDashboard {...props} />
    </Suspense>
  )
}

async function EditDashboard({ params }: PageProps<"/private-view/config/dashboards/[...ref]">) {
  const { site, key } = parseRef((await params).ref) ?? notFound()
  const base = configBase()
  const viewer = await requireEditor(dashboardHref(base, refOf(site, key)))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [got, { endpoints }, { sites }, { templates }, repos] = await Promise.all([
    api.getDashboard({ site, key }).catch((err) => {
      if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
      throw err
    }),
    api.listEndpoints({}),
    api.listSites({}),
    api.listCheckTemplates({}),
    gitRepos(viewer),
  ])
  if (!got.dashboard) notFound()
  const origin = rowOrigin(got.source, got.repo)
  const fromConfig = origin === "config"
  return (
    <GitModeProvider repos={repos}>
      <div className="argus-config grid max-w-3xl gap-6">
        <h1 className="text-2xl font-semibold wrap-anywhere">{got.dashboard.title || key}</h1>
        {fromConfig && (
          <Alert variant="destructive">
            <LockIcon />
            <AlertDescription>This dashboard is defined in the config file. Edit it there.</AlertDescription>
          </Alert>
        )}
        {origin === "repo" && (
          <Alert>
            <GitBranchIcon />
            <AlertDescription>This dashboard is defined in {got.repo}.</AlertDescription>
          </Alert>
        )}
        <DashboardForm
          key={freshFormKey()}
          initial={dashboardToFields(got.dashboard, refSet(endpoints))}
          existing
          readOnly={fromConfig}
          propose={origin === "repo"}
          repo={got.repo}
          implicit={got.implicit}
          endpoints={endpointOptions(endpoints)}
          sites={siteKeys(sites)}
          templates={templates.map(templateOption)}
          cancelHref={dashboardsHref(base)}
        />
        {!fromConfig && <DeleteDashboard site={site} dashboardKey={key} propose={origin === "repo"} />}
      </div>
    </GitModeProvider>
  )
}
