import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { adminClient } from "@/lib/api"
import { configBase, freshFormKey, gitMode, newTargetHref, requireEditor, secretsEnabled, targetsHref } from "@/lib/editor"
import { emptyTarget } from "@/lib/target-form"
import { GitModeProvider } from "../../git-mode"
import { NotEditor } from "../../NotEditor"
import { siteKeys } from "../../sites/options"
import { TargetForm } from "../TargetForm"

export default function Page() {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <NewTarget />
    </Suspense>
  )
}

async function NewTarget() {
  const base = configBase()
  const viewer = await requireEditor(newTargetHref(base))
  if (!viewer) return <NotEditor />
  const [{ sites }, git, secrets] = await Promise.all([
    adminClient(viewer).listSites({}),
    gitMode(viewer),
    secretsEnabled(viewer),
  ])
  return (
    <GitModeProvider git={git}>
      <div className="seer-config grid max-w-3xl gap-6">
        <h1 className="text-2xl font-semibold">New alert target</h1>
        <TargetForm
          key={freshFormKey()}
          initial={emptyTarget}
          propose={git !== null}
          secrets={secrets}
          sites={siteKeys(sites)}
          cancelHref={targetsHref(base)}
        />
      </div>
    </GitModeProvider>
  )
}
