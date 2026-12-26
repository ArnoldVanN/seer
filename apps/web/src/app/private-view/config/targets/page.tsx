import Link from "next/link"
import { Suspense } from "react"
import { DashboardSkeleton, EmptyState } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { adminClient } from "@/lib/api"
import { refOf } from "@/lib/refs"
import {
  configBase,
  gitMode,
  newTargetHref,
  proposedNotice,
  requireEditor,
  targetHref,
  targetsHref,
  unlessDeleted,
} from "@/lib/editor"
import { rowOrigin } from "@/lib/row-origin"
import { describeTarget, TARGET_TYPES } from "@/lib/target-form"
import { ConfigNav } from "../ConfigNav"
import { GitBanner } from "../GitBanner"
import { NotEditor } from "../NotEditor"
import { TargetTable } from "./TargetTable"

export default function Page(props: PageProps<"/private-view/config/targets">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <Targets {...props} />
    </Suspense>
  )
}

async function Targets({ searchParams }: PageProps<"/private-view/config/targets">) {
  const base = configBase()
  const viewer = await requireEditor(targetsHref(base))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [{ targets: items }, git] = await Promise.all([api.listAlertTargets({}), gitMode(viewer)])
  // Fetched one by one for where each sends to. There are only ever a few.
  const targets = (
    await Promise.all(items.map((t) => unlessDeleted(api.getAlertTarget({ site: t.site, key: t.key }))))
  ).flatMap((r) => (r?.target ? [{ ...r, target: r.target }] : []))
  const notice = noticeFor(await searchParams)

  return (
    <div className="argus-config grid gap-6">
      <ConfigNav base={base} active="targets" />
      <GitBanner git={git} />
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold">Alert targets</h1>
          <p className="text-sm text-muted-foreground">
            Named places to send alerts. An endpoint&apos;s alert picks one in its Send to field. A target without a
            site is available to every endpoint, and a site&apos;s target only to that site&apos;s endpoints. Targets
            from the config file can only be edited there.
          </p>
        </div>
        <Button asChild className="argus-button">
          <Link href={newTargetHref(base)}>New target</Link>
        </Button>
      </div>
      {notice && (
        <Alert>
          <AlertDescription>{notice}</AlertDescription>
        </Alert>
      )}
      {targets.length === 0 ? (
        <EmptyState>No alert targets. Endpoints can&apos;t send alerts until one is created.</EmptyState>
      ) : (
        <TargetTable
          rows={targets.map(({ target: t, urlHost, source, repo }) => ({
            key: t.key,
            href: targetHref(base, refOf(t.site, t.key)),
            type: TARGET_TYPES.find((o) => o.value === t.kind.case)?.label ?? t.kind.case ?? "",
            sendsTo: describeTarget(t, urlHost),
            site: t.site,
            origin: rowOrigin(source, repo),
          }))}
        />
      )}
    </div>
  )
}

function noticeFor(q: Record<string, string | string[] | undefined>): string | null {
  const proposed = proposedNotice(q)
  if (proposed) return proposed
  const one = (v: string | string[] | undefined) => (typeof v === "string" ? v : null)
  const saved = one(q.saved)
  if (saved) return `Saved ${saved}. Alerts sent from now on use the change.`
  const deleted = one(q.deleted)
  if (deleted) return `Deleted ${deleted}.`
  return null
}
