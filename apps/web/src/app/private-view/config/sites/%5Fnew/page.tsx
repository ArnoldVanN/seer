import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { adminClient } from "@/lib/api"
import { configBase, freshFormKey, gitRepos, newSiteHref, requireEditor, sitesHref } from "@/lib/editor"
import { emptySite } from "@/lib/site-form"
import { GitModeProvider } from "../../git-mode"
import { NotEditor } from "../../NotEditor"
import { dashboardOptions, takenHosts } from "../options"
import { SiteForm } from "../SiteForm"

export default function Page() {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <NewSite />
    </Suspense>
  )
}

async function NewSite() {
  const base = configBase()
  const viewer = await requireEditor(newSiteHref(base))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [{ dashboards }, { sites }, repos] = await Promise.all([
    api.listDashboards({}),
    api.listSites({}),
    gitRepos(viewer),
  ])
  return (
    <GitModeProvider repos={repos}>
      <div className="argus-config grid max-w-3xl gap-6">
        <h1 className="text-2xl font-semibold">New site</h1>
        <SiteForm
          key={freshFormKey()}
          initial={emptySite}
          dashboards={dashboardOptions(dashboards)}
          takenHosts={takenHosts(sites)}
          cancelHref={sitesHref(base)}
        />
      </div>
    </GitModeProvider>
  )
}
