import Link from "next/link"
import { Suspense } from "react"
import { DashboardSkeleton, EmptyState } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { adminClient } from "@/lib/api"
import { configBase, newTargetHref, requireEditor, targetHref, targetsHref, unlessDeleted } from "@/lib/editor"
import { describeTarget, TARGET_TYPES } from "@/lib/target-form"
import { ConfigNav } from "../ConfigNav"
import { NotEditor } from "../NotEditor"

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
  const { targets: items } = await api.listAlertTargets({})
  // Fetched one by one for where each sends to. There are only ever a few.
  const targets = (await Promise.all(items.map((t) => unlessDeleted(api.getAlertTarget({ key: t.key }))))).flatMap(
    (r) => (r?.target ? [{ target: r.target, urlHost: r.urlHost }] : []),
  )
  const notice = noticeFor(await searchParams)

  return (
    <div className="seer-config grid gap-6">
      <ConfigNav base={base} active="targets" />
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold">Alert targets</h1>
          <p className="text-sm text-muted-foreground">
            Named places to send alerts besides the providers under alerting in the config file, so each site can have
            its own. An endpoint&apos;s alert picks a target in its Send to field.
          </p>
        </div>
        <Button asChild className="seer-button">
          <Link href={newTargetHref(base)}>New target</Link>
        </Button>
      </div>
      {notice && (
        <Alert>
          <AlertDescription>{notice}</AlertDescription>
        </Alert>
      )}
      {targets.length === 0 ? (
        <EmptyState>No alert targets. Alerts go to the providers under alerting in the config file.</EmptyState>
      ) : (
        <Table className="seer-config-table">
          <TableHeader>
            <TableRow>
              <TableHead>Target</TableHead>
              <TableHead>Type</TableHead>
              <TableHead>Sends to</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {targets.map(({ target: t, urlHost }) => (
              <TableRow key={t.key}>
                <TableCell>
                  <Link href={targetHref(base, t.key)} className="font-medium hover:underline">
                    {t.key}
                  </Link>
                </TableCell>
                <TableCell>{TARGET_TYPES.find((o) => o.value === t.kind.case)?.label ?? t.kind.case}</TableCell>
                <TableCell className="text-xs whitespace-normal">{describeTarget(t, urlHost)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </div>
  )
}

function noticeFor(q: Record<string, string | string[] | undefined>): string | null {
  const one = (v: string | string[] | undefined) => (typeof v === "string" ? v : null)
  const saved = one(q.saved)
  if (saved) return `Saved ${saved}. Alerts sent from now on use the change.`
  const deleted = one(q.deleted)
  if (deleted) return `Deleted ${deleted}.`
  return null
}
