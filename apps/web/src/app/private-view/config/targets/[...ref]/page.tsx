import { Code, ConnectError } from "@connectrpc/connect"
import { GitBranchIcon, LockIcon } from "lucide-react"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { adminClient } from "@/lib/api"
import {
  configBase,
  freshFormKey,
  gitRepos,
  requireEditor,
  secretsEnabled,
  targetHref,
  targetsHref,
} from "@/lib/editor"
import { parseRef, refOf } from "@/lib/refs"
import { rowOrigin } from "@/lib/row-origin"
import { targetToFields } from "@/lib/target-form"
import { GitModeProvider } from "../../git-mode"
import { NotEditor } from "../../NotEditor"
import { siteKeys } from "../../sites/options"
import { DeleteTarget } from "../DeleteTarget"
import { TargetForm } from "../TargetForm"

export default function Page(props: PageProps<"/private-view/config/targets/[...ref]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <EditTarget {...props} />
    </Suspense>
  )
}

async function EditTarget({ params }: PageProps<"/private-view/config/targets/[...ref]">) {
  const { site, key } = parseRef((await params).ref) ?? notFound()
  const base = configBase()
  const viewer = await requireEditor(targetHref(base, refOf(site, key)))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [{ target, urlHost, source, repo }, { sites }, repos, secrets] = await Promise.all([
    api.getAlertTarget({ site, key }).catch((err) => {
      if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
      throw err
    }),
    api.listSites({}),
    gitRepos(viewer),
    secretsEnabled(viewer),
  ])
  if (!target) notFound()
  const origin = rowOrigin(source, repo)
  const fromConfig = origin === "config"
  return (
    <GitModeProvider repos={repos}>
      <div className="argus-config grid max-w-3xl gap-6">
        <h1 className="text-2xl font-semibold">{key}</h1>
        {fromConfig && (
          <Alert variant="destructive">
            <LockIcon />
            <AlertDescription>This target is defined in the config file. Edit it there.</AlertDescription>
          </Alert>
        )}
        {origin === "repo" && (
          <Alert>
            <GitBranchIcon />
            <AlertDescription>This target is defined in {repo}.</AlertDescription>
          </Alert>
        )}
        <TargetForm
          key={freshFormKey()}
          initial={targetToFields(target)}
          existing
          readOnly={fromConfig}
          propose={origin === "repo"}
          repo={repo}
          secrets={secrets}
          sites={siteKeys(sites)}
          urlHost={urlHost}
          cancelHref={targetsHref(base)}
        />
        {!fromConfig && <DeleteTarget site={site} targetKey={key} propose={origin === "repo"} />}
      </div>
    </GitModeProvider>
  )
}
