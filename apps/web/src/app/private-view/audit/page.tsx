import { timestampDate } from "@bufbuild/protobuf/wkt"
import { type AuditEntry, ActorKind } from "@argus/protos/audit"
import Link from "next/link"
import { Suspense } from "react"
import { DashboardSkeleton, EmptyState } from "@/components/DashboardPage"
import { formatInstant } from "@/components/format"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { adminClient, auditClient } from "@/lib/api"
import { auditBase, requireAdmin } from "@/lib/user-admin"
import { NotAdmin } from "../users/NotAdmin"

export default function Page(props: PageProps<"/private-view/audit">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <AuditLog {...props} />
    </Suspense>
  )
}

const PAGE_SIZE = 100

// The URL's filters. scope=deployment shows deployment-wide items only.
type Filters = { site: string; scope: string; actor: string; kind: string; key: string }

const FILTER_NAMES = ["site", "scope", "actor", "kind", "key"] as const

const KIND_LABELS: Record<string, string> = {
  site: "site",
  dashboard: "dashboard",
  endpoint: "endpoint",
  alert_target: "alert target",
  maintenance_window: "maintenance window",
  check_template: "check template",
  secret: "secret",
  incident: "incident",
  status_update: "status update",
  subscriber: "subscriber",
  user: "user",
}

async function AuditLog({ searchParams }: PageProps<"/private-view/audit">) {
  const base = auditBase()
  const viewer = await requireAdmin(base)
  if (!viewer) return <NotAdmin />
  const q = await searchParams
  const param = (name: string) => (typeof q[name] === "string" ? q[name] : "")
  const filters: Filters = {
    site: param("site"),
    scope: param("scope"),
    actor: param("actor"),
    kind: param("kind"),
    key: param("key"),
  }
  const pageToken = param("page")
  const [{ entries, nextPageToken }, { sites }] = await Promise.all([
    auditClient(viewer).listAuditEntries({
      site: filters.site,
      deploymentOnly: filters.scope === "deployment",
      actor: filters.actor,
      kind: filters.kind,
      key: filters.key,
      pageSize: PAGE_SIZE,
      pageToken,
    }),
    adminClient(viewer).listSites({}),
  ])
  const href = (change: Partial<Filters> & { page?: string }) => {
    const next = new URLSearchParams()
    for (const name of FILTER_NAMES) {
      const v = name in change ? change[name] : filters[name]
      if (v) next.set(name, v)
    }
    if (change.page) next.set("page", change.page)
    const s = next.toString()
    return s ? `${base}?${s}` : base
  }
  const filtered = FILTER_NAMES.some((n) => filters[n])
  const allSites = !filters.site && filters.scope !== "deployment"

  return (
    <div className="argus-audit grid gap-6">
      <div>
        <h1 className="text-2xl font-semibold">Audit log</h1>
        <p className="text-sm text-muted-foreground">
          Who changed what, through the config editor, the admin API or the config. Secret values such as header values,
          alert target URLs and push tokens are never stored, only that they changed.
        </p>
      </div>
      <nav className="flex flex-wrap gap-2" aria-label="Sites">
        <ScopeLink href={href({ site: "", scope: "" })} active={allSites}>
          Everything
        </ScopeLink>
        <ScopeLink
          href={href({ site: "", scope: "deployment" })}
          active={filters.scope === "deployment" && !filters.site}
        >
          Deployment-wide
        </ScopeLink>
        {sites.map((s) => (
          <ScopeLink key={s.key} href={href({ site: s.key, scope: "" })} active={filters.site === s.key}>
            {s.key}
          </ScopeLink>
        ))}
      </nav>
      {(filters.actor || filters.kind) && (
        <p className="text-sm text-muted-foreground">
          {filterSummary(filters)}{" "}
          <Link href={href({ actor: "", kind: "", key: "" })} className="underline">
            Clear filters
          </Link>
        </p>
      )}
      {entries.length === 0 ? (
        <EmptyState>{pageToken ? "No older entries." : filtered ? "No entries match." : "No changes yet."}</EmptyState>
      ) : (
        <Table className="argus-audit-table">
          <TableHeader>
            <TableRow>
              <TableHead>When</TableHead>
              <TableHead>Who</TableHead>
              <TableHead>Change</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {entries.map((e) => (
              <TableRow key={String(e.id)} className="align-top">
                <TableCell className="text-xs whitespace-nowrap tabular-nums">
                  {e.at && formatInstant(timestampDate(e.at).toISOString())}
                </TableCell>
                <TableCell>
                  <Link href={href({ actor: e.actor?.id ?? "", page: "" })} className="hover:underline">
                    {actorLabel(e)}
                  </Link>
                </TableCell>
                <TableCell className="grid gap-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span>
                      {actionLabel(e)}{" "}
                      <Link href={href({ kind: e.kind, key: e.key, page: "" })} className="font-medium hover:underline">
                        {itemLabel(e)}
                      </Link>
                    </span>
                    {e.site && e.kind !== "site" && (
                      <Link href={href({ site: e.site, scope: "", page: "" })}>
                        <Badge variant="outline">{e.site}</Badge>
                      </Link>
                    )}
                    {e.proposedIn && (
                      <a href={e.proposedIn} className="text-xs underline" target="_blank" rel="noreferrer">
                        Pull request
                      </a>
                    )}
                  </div>
                  {e.action === "update" && e.changes.length > 0 && (
                    <ul className="text-xs text-muted-foreground">
                      {e.changes.map((c) => (
                        <li key={c.field} className="wrap-anywhere">
                          <span className="font-mono">{c.field}</span>:{" "}
                          {c.redacted ? (
                            "changed (secret value hidden)"
                          ) : (
                            <>
                              {value(c.oldValue)} → {value(c.newValue)}
                            </>
                          )}
                        </li>
                      ))}
                    </ul>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      {(nextPageToken || pageToken) && (
        <nav className="flex gap-2" aria-label="Pages">
          {pageToken && (
            <Button asChild variant="outline" size="sm">
              <Link href={href({})}>Newest</Link>
            </Button>
          )}
          {nextPageToken && (
            <Button asChild variant="outline" size="sm">
              <Link href={href({ page: nextPageToken })}>Older</Link>
            </Button>
          )}
        </nav>
      )}
    </div>
  )
}

function ScopeLink({ href, active, children }: { href: string; active: boolean; children: React.ReactNode }) {
  return (
    <Button asChild size="sm" variant={active ? "default" : "outline"}>
      <Link href={href} aria-current={active ? "page" : undefined}>
        {children}
      </Link>
    </Button>
  )
}

function filterSummary(f: Filters): string {
  const parts = ["Showing changes"]
  if (f.kind) {
    const kind = KIND_LABELS[f.kind] ?? f.kind
    parts.push(f.key ? `to ${kind} ${f.key}` : `to every ${kind}`)
  }
  if (f.actor) parts.push(`by ${f.actor}`)
  return `${parts.join(" ")}.`
}

function actorLabel(e: AuditEntry): string {
  const a = e.actor
  if (!a) return "Unknown"
  switch (a.kind) {
    case ActorKind.USER:
      return a.name || a.id
    case ActorKind.API_KEY:
      return `API key ${a.id}`
    case ActorKind.SYSTEM:
      return a.id === "config" ? "Config file" : a.name || a.id
  }
  return a.name || a.id
}

function actionLabel(e: AuditEntry): string {
  const kind = KIND_LABELS[e.kind] ?? e.kind
  switch (e.action) {
    case "create":
      return `Created ${kind}`
    case "update":
      return `Changed ${kind}`
    case "delete":
      return `Deleted ${kind}`
    case "save":
      return `Saved ${kind}`
    case "propose":
      return `Proposed a change to ${kind}`
    case "revoke_sessions":
      return "Revoked the sessions of user"
  }
  return `${e.action} ${kind}`
}

function itemLabel(e: AuditEntry): string {
  if (e.kind === "incident" || e.kind === "status_update" || e.kind === "subscriber") {
    return e.name ? `${e.name} (#${e.key})` : `#${e.key}`
  }
  return e.name && e.name !== e.key ? `${e.name} (${e.key})` : e.key
}

// Values arrive JSON-encoded. Strings are shown without quotes.
function value(raw: string): string {
  if (!raw) return "unset"
  try {
    const v: unknown = JSON.parse(raw)
    return typeof v === "string" ? v : JSON.stringify(v)
  } catch {
    return raw
  }
}
