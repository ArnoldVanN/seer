import { Code, ConnectError } from "@connectrpc/connect"
import { LockIcon } from "lucide-react"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Source } from "@seer/protos/admin"
import { adminClient } from "@/lib/api"
import { configBase, freshFormKey, requireEditor, siteHref, sitesHref } from "@/lib/editor"
import { siteToFields } from "@/lib/site-form"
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
  const [got, { dashboards }, { sites }] = await Promise.all([
    api.getSite({ key }).catch((err) => {
      if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
      throw err
    }),
    api.listDashboards({}),
    api.listSites({}),
  ])
  if (!got.site) notFound()
  const fromConfig = got.source !== Source.API
  return (
    <div className="seer-config grid max-w-3xl gap-6">
      <h1 className="text-2xl font-semibold">{got.site.ui?.title || key}</h1>
      {fromConfig && (
        <Alert variant="destructive">
          <LockIcon />
          <AlertDescription>This site is defined in the config file. Edit it there.</AlertDescription>
        </Alert>
      )}
      <SiteForm key={freshFormKey()}
        initial={siteToFields(got.site)}
        existing
        readOnly={fromConfig}
        dashboards={dashboardOptions(dashboards)}
        takenHosts={takenHosts(sites, key)}
        cancelHref={sitesHref(base)}
      />
      {!fromConfig && <DeleteSite siteKey={key} />}
    </div>
  )
}
