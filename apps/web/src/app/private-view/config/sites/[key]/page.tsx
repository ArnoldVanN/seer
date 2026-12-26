import { Code, ConnectError } from "@connectrpc/connect"
import { refSet } from "@/lib/refs"
import { GitBranchIcon, LockIcon } from "lucide-react"
import Link from "next/link"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { adminClient } from "@/lib/api"
import { currentSite } from "@/lib/data"
import { configBase, freshFormKey, gitRepos, requireEditor, siteHref, sitesHref } from "@/lib/editor"
import { canManageUsers } from "@/lib/roles"
import { rowOrigin } from "@/lib/row-origin"
import { siteToFields } from "@/lib/site-form"
import { auditBase } from "@/lib/user-admin"
import { GitBanner } from "../../GitBanner"
import { GitModeProvider } from "../../git-mode"
import { NotEditor } from "../../NotEditor"
import { DeleteSite } from "../DeleteSite"
import { dashboardOptions, takenHosts } from "../options"
import { SiteForm } from "../SiteForm"

export default function Page(props: PageProps<"/private-view/config/sites/[key]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <EditSite {...props} />
    </Suspense>
  )
}

async function EditSite({ params }: PageProps<"/private-view/config/sites/[key]">) {
  const { key } = await params
  const base = configBase()
  const viewer = await requireEditor(siteHref(base, key))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [got, { dashboards }, { sites }, repos, here] = await Promise.all([
    api.getSite({ key }).catch((err) => {
      if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
      throw err
    }),
    api.listDashboards({}),
    api.listSites({}),
    gitRepos(viewer),
    currentSite(),
  ])
  if (!got.site) notFound()
  const origin = rowOrigin(got.source, got.repo)
  const fromConfig = origin === "config"
  return (
    <GitModeProvider repos={repos}>
      <div className="argus-config grid max-w-3xl gap-6">
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <h1 className="text-2xl font-semibold wrap-anywhere">{got.site.ui?.title || key}</h1>
          {canManageUsers(viewer.role) && (
            <Link href={`${auditBase()}?site=${encodeURIComponent(key)}`} className="text-sm underline">
              Audit log
            </Link>
          )}
        </div>
        {fromConfig && (
          <Alert variant="destructive">
            <LockIcon />
            <AlertDescription>This site is defined in the config file. Edit it there.</AlertDescription>
          </Alert>
        )}
        {origin === "repo" && (
          <Alert>
            <GitBranchIcon />
            <AlertDescription>This site is defined in {got.repo}.</AlertDescription>
          </Alert>
        )}
        <GitBanner git={repos.sites[key] ?? null} />
        <SiteForm
          key={freshFormKey()}
          initial={siteToFields(got.site, refSet(dashboards))}
          existing
          readOnly={fromConfig}
          propose={origin === "repo"}
          dashboards={dashboardOptions(dashboards)}
          takenHosts={takenHosts(sites, key)}
          servesThisHost={here.key === key}
          cancelHref={sitesHref(base)}
        />
        {!fromConfig && <DeleteSite siteKey={key} propose={origin === "repo"} />}
      </div>
    </GitModeProvider>
  )
}
