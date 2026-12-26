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
  maintenanceHref,
  newWindowHref,
  proposedNotice,
  requireEditor,
  unlessDeleted,
  windowHref,
} from "@/lib/editor"
import { rowOrigin } from "@/lib/row-origin"
import { describeSchedule, windowState } from "@/lib/maintenance-form"
import { ConfigNav } from "../ConfigNav"
import { GitBanner } from "../GitBanner"
import { NotEditor } from "../NotEditor"
import { WindowTable } from "./WindowTable"

export default function Page(props: PageProps<"/private-view/config/maintenance">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <Windows {...props} />
    </Suspense>
  )
}

async function Windows({ searchParams }: PageProps<"/private-view/config/maintenance">) {
  const base = configBase()
  const viewer = await requireEditor(maintenanceHref(base))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [{ windows: items }, git] = await Promise.all([api.listMaintenanceWindows({}), gitMode(viewer)])
  // There are only ever a few windows, so each is fetched for its schedule.
  const windows = (
    await Promise.all(items.map((w) => unlessDeleted(api.getMaintenanceWindow({ site: w.site, key: w.key }))))
  ).filter((w) => w !== undefined)
  const now = new Date()
  const notice = noticeFor(await searchParams)

  return (
    <div className="argus-config grid gap-6">
      <ConfigNav base={base} active="maintenance" />
      <GitBanner git={git} />
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold">Maintenance</h1>
          <p className="text-sm text-muted-foreground">
            Planned maintenance for some endpoints. Their checks keep running, but results inside a window don&apos;t
            count toward uptime and don&apos;t alert, and dashboards show the endpoints as under maintenance. Windows
            from the config file can only be edited there.
          </p>
        </div>
        <Button asChild className="argus-button">
          <Link href={newWindowHref(base)}>New window</Link>
        </Button>
      </div>
      {notice && (
        <Alert>
          <AlertDescription>{notice}</AlertDescription>
        </Alert>
      )}
      {windows.length === 0 ? (
        <EmptyState>No maintenance windows.</EmptyState>
      ) : (
        <WindowTable
          rows={windows.flatMap(({ window: w, source, repo }) =>
            w
              ? [
                  {
                    key: w.key,
                    title: w.title,
                    href: windowHref(base, refOf(w.site, w.key)),
                    site: w.site,
                    schedule: describeSchedule(w),
                    endpoints: w.endpointKeys.length,
                    state: windowState(w, now),
                    origin: rowOrigin(source, repo),
                  },
                ]
              : [],
          )}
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
  if (saved) return `Saved ${saved}. Every replica applies it within a few seconds.`
  const deleted = one(q.deleted)
  if (deleted) return `Deleted ${deleted}.`
  return null
}
