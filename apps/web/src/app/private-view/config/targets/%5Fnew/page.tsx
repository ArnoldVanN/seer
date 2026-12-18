import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { configBase, freshFormKey, newTargetHref, requireEditor, targetsHref } from "@/lib/editor"
import { emptyTarget } from "@/lib/target-form"
import { NotEditor } from "../../NotEditor"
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
  return (
    <div className="seer-config grid max-w-3xl gap-6">
      <h1 className="text-2xl font-semibold">New alert target</h1>
      <TargetForm key={freshFormKey()} initial={emptyTarget} cancelHref={targetsHref(base)} />
    </div>
  )
}
