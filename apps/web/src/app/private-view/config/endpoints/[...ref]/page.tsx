import { Code, ConnectError } from "@connectrpc/connect"
import { ArchiveRestoreIcon, GitBranchIcon, LockIcon } from "lucide-react"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { adminClient } from "@/lib/api"
import { configBase, endpointHref, freshFormKey, gitRepos, requireEditor, secretsEnabled } from "@/lib/editor"
import { parseRef, refOf } from "@/lib/refs"
import { rowOrigin } from "@/lib/row-origin"
import { endpointToFields, targetOptions } from "@/lib/endpoint-form"
import { DeleteEndpoint } from "../../DeleteEndpoint"
import { EndpointForm } from "../../EndpointForm"
import { GitModeProvider } from "../../git-mode"
import { NotEditor } from "../../NotEditor"
import { siteKeys } from "../../sites/options"

export default function Page(props: PageProps<"/private-view/config/endpoints/[...ref]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <EditEndpoint {...props} />
    </Suspense>
  )
}

async function EditEndpoint({ params }: PageProps<"/private-view/config/endpoints/[...ref]">) {
  const { site, key } = parseRef((await params).ref) ?? notFound()
  const base = configBase()
  const viewer = await requireEditor(endpointHref(base, refOf(site, key)))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [got, { targets }, { sites }, repos, secrets] = await Promise.all([
    api.getEndpoint({ site, key }).catch((err) => {
      if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
      throw err
    }),
    api.listAlertTargets({}),
    api.listSites({}),
    gitRepos(viewer),
    secretsEnabled(viewer),
  ])
  if (!got.endpoint) notFound()
  const origin = rowOrigin(got.source, got.repo)
  const fromConfig = origin === "config"
  return (
    <GitModeProvider repos={repos}>
      <div className="argus-config grid max-w-3xl gap-6">
        <h1 className="text-2xl font-semibold wrap-anywhere">{got.endpoint.name || key}</h1>
        {got.deleted && (
          <Alert>
            <ArchiveRestoreIcon />
            <AlertDescription>This endpoint was deleted and its history kept. Save to restore it.</AlertDescription>
          </Alert>
        )}
        {fromConfig && (
          <Alert variant="destructive">
            <LockIcon />
            <AlertDescription>This endpoint is defined in the config file. Edit it there.</AlertDescription>
          </Alert>
        )}
        {origin === "repo" && (
          <Alert>
            <GitBranchIcon />
            <AlertDescription>This endpoint is defined in {got.repo}.</AlertDescription>
          </Alert>
        )}
        <EndpointForm
          key={freshFormKey()}
          initial={endpointToFields(got.endpoint)}
          existing
          readOnly={fromConfig}
          propose={origin === "repo"}
          repo={got.repo}
          secrets={secrets}
          targets={targetOptions(targets)}
          sites={siteKeys(sites)}
          cancelHref={base}
        />
        {!fromConfig && !got.deleted && <DeleteEndpoint site={site} endpointKey={key} propose={origin === "repo"} />}
      </div>
    </GitModeProvider>
  )
}
