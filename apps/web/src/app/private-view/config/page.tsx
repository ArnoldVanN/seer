import Link from "next/link"
import { Suspense } from "react"
import { DashboardSkeleton, EmptyState } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { adminClient } from "@/lib/api"
import { refOf } from "@/lib/refs"
import { configBase, endpointHref, gitMode, newEndpointHref, proposedNotice, requireEditor } from "@/lib/editor"
import { rowOrigin } from "@/lib/row-origin"
import { ConfigNav } from "./ConfigNav"
import { EndpointTable } from "./EndpointTable"
import { GitBanner } from "./GitBanner"
import { NotEditor } from "./NotEditor"

export default function Page(props: PageProps<"/private-view/config">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <ConfigHome {...props} />
    </Suspense>
  )
}

async function ConfigHome({ searchParams }: PageProps<"/private-view/config">) {
  const base = configBase()
  const viewer = await requireEditor(base)
  if (!viewer) return <NotEditor />
  const [{ endpoints }, git] = await Promise.all([adminClient(viewer).listEndpoints({}), gitMode(viewer)])
  const notice = noticeFor(await searchParams)

  return (
    <div className="argus-config grid gap-6">
      <ConfigNav base={base} active="endpoints" />
      <GitBanner git={git} />
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold">Endpoints</h1>
          <p className="text-sm text-muted-foreground">
            Endpoints you add here are {git ? `added to ${git.repo}` : "stored in the database"}, next to the config
            file&apos;s. Those from the config file can only be edited there.
          </p>
        </div>
        <div className="flex gap-2">
          <Button asChild className="argus-button">
            <Link href={newEndpointHref(base)}>New endpoint</Link>
          </Button>
        </div>
      </div>
      {notice && (
        <Alert>
          <AlertDescription>{notice}</AlertDescription>
        </Alert>
      )}
      {endpoints.length === 0 ? (
        <EmptyState>No endpoints yet.</EmptyState>
      ) : (
        <EndpointTable
          rows={endpoints.map((e) => ({
            key: e.key,
            href: endpointHref(base, refOf(e.site, e.key)),
            name: e.name,
            site: e.site,
            type: e.type,
            origin: rowOrigin(e.source, e.repo),
            state: !e.enabled ? "Disabled" : e.paused ? "Paused" : "Active",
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
  if (saved) return `Saved ${saved}. Every replica applies it within a few seconds.`
  const disabled = one(q.disabled)
  if (disabled) return `Deleted ${disabled}. Its history is kept. Save it again to restore it.`
  const deleted = one(q.deleted)
  if (deleted) return `Deleted ${deleted} and its history.`
  return null
}
