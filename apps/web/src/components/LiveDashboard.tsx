"use client"

import { Code, ConnectError, createClient } from "@connectrpc/connect"
import { createConnectTransport } from "@connectrpc/connect-web"
import { timestampDate } from "@bufbuild/protobuf/wkt"
import { StatusService } from "@argus/protos/public"
import { PrivateStatusService } from "@argus/protos/private"
import { ChevronRight, Search, X } from "lucide-react"
import Link from "next/link"
import { useRouter, useSearchParams } from "next/navigation"
import { type ReactNode, useEffect, useMemo, useState, useSyncExternalStore } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible"
import { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput } from "@/components/ui/input-group"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { toStatus } from "@/lib/convert"
import { incidentHref, isOpen } from "@/lib/incidents"
import { cn } from "@/lib/utils"
import type { DashboardView, EndpointView, IncidentView, Status } from "@/lib/types"
import { formatAgo, formatUptime } from "./format"
import { HistoryBars } from "./HistoryBars"
import { IncidentBanners } from "./IncidentBanners"
import { MaintenanceNotices } from "./MaintenanceNotices"

type Props = {
  initial: DashboardView
  scope: "public" | "private"
  linkBase: string
  range: string
  // Rendered below the status banner, incidents and maintenance notices. The controls
  // join the search and status filter when those are shown, and sit beside
  // the heading otherwise.
  tabs: ReactNode
  heading: ReactNode
  controls: ReactNode
}

// A clock for "12s ago" labels, ticking every 5s. The server snapshot is null
// so server HTML and hydration agree, and the times appear right after.
const CLOCK_MS = 5000
function subscribeClock(onTick: () => void) {
  const t = setInterval(onTick, CLOCK_MS)
  return () => clearInterval(t)
}
// Rounded so repeated reads within one tick return the same value.
const clockSnapshot = () => Math.floor(Date.now() / CLOCK_MS) * CLOCK_MS
const serverClockSnapshot = () => null

// How long an endpoint revealed from a maintenance notice stays highlighted.
const HIGHLIGHT_MS = 2000

// Search and status filters only appear once a dashboard has this many
// endpoints; below that they're clutter.
const TOOLBAR_MIN_ENDPOINTS = 4

type Filter = "all" | "down" | "unstable"
const FILTERS: Filter[] = ["all", "down", "unstable"]

// The search and filter live in ?q= and ?status= so a filtered view can be
// shared. replaceState keeps typing out of the back-button history, and Next
// syncs it into useSearchParams.
function setUrlParam(name: string, value: string) {
  const params = new URLSearchParams(window.location.search)
  if (value) params.set(name, value)
  else params.delete(name)
  const qs = params.toString()
  window.history.replaceState(null, "", qs ? `?${qs}` : window.location.pathname)
}

// "unstable": currently up, but with failed checks in the shown range.
function matchesFilter(e: EndpointView, f: Filter): boolean {
  if (f === "down") return e.status === "down"
  if (f === "unstable")
    return (
      e.status !== "down" &&
      e.status !== "paused" &&
      e.status !== "maintenance" &&
      e.history.some((b) => b.successes < b.checks)
    )
  return true
}

function matchesQuery(e: EndpointView, section: string, q: string): boolean {
  return !q || [e.name, e.key, e.description, section].some((s) => s.toLowerCase().includes(q))
}

// Collapsed sections are remembered by title per dashboard in localStorage. Read through
// useSyncExternalStore so the server render (everything expanded) hydrates
// cleanly; the raw string is the snapshot so it's stable between reads.
const COLLAPSE_EVENT = "argus:collapse"
function subscribeCollapsed(onChange: () => void) {
  window.addEventListener("storage", onChange)
  window.addEventListener(COLLAPSE_EVENT, onChange)
  return () => {
    window.removeEventListener("storage", onChange)
    window.removeEventListener(COLLAPSE_EVENT, onChange)
  }
}
function readCollapsed(storageKey: string): string {
  try {
    return localStorage.getItem(storageKey) ?? "[]"
  } catch {
    return "[]"
  }
}
function writeCollapsed(storageKey: string, titles: string[]) {
  try {
    localStorage.setItem(storageKey, JSON.stringify(titles))
  } catch {}
  window.dispatchEvent(new Event(COLLAPSE_EVENT))
}
function useCollapsedSections(dashboardKey: string) {
  const storageKey = `argus:collapsed:${dashboardKey}`
  const raw = useSyncExternalStore(
    subscribeCollapsed,
    () => readCollapsed(storageKey),
    () => "[]",
  )
  const collapsed = useMemo(() => {
    try {
      const v: unknown = JSON.parse(raw)
      return new Set(Array.isArray(v) ? v.filter((g): g is string => typeof g === "string") : [])
    } catch {
      return new Set<string>()
    }
  }, [raw])
  const toggle = (title: string) => {
    const next = new Set(collapsed)
    if (!next.delete(title)) next.add(title)
    writeCollapsed(storageKey, [...next])
  }
  return [collapsed, toggle] as const
}

// Renders a dashboard and keeps it live over the WatchStatus stream. On
// reconnect it refreshes the server-rendered snapshot to catch anything missed.
export function LiveDashboard({ initial, scope, linkBase, range, tabs, heading, controls }: Props) {
  const [dash, setDash] = useState(initial)
  const [snapshot, setSnapshot] = useState(initial)
  const [live, setLive] = useState(false)
  const now = useSyncExternalStore(subscribeClock, clockSnapshot, serverClockSnapshot)
  const searchParams = useSearchParams()
  const [query, setQueryState] = useState(() => searchParams.get("q") ?? "")
  const [filter, setFilterState] = useState<Filter>(() => {
    const v = searchParams.get("status") as Filter
    return FILTERS.includes(v) ? v : "all"
  })
  const setQuery = (v: string) => {
    setQueryState(v)
    setUrlParam("q", v)
  }
  const setFilter = (v: Filter) => {
    setFilterState(v)
    setUrlParam("status", v === "all" ? "" : v)
  }
  const [collapsed, toggleSection] = useCollapsedSections(initial.key)
  // n makes revealing the same endpoint again restart the highlight.
  const [highlight, setHighlight] = useState<{ key: string; n: number } | null>(null)
  const router = useRouter()

  // A new server snapshot (range change, router.refresh) replaces live state.
  if (snapshot !== initial) {
    setSnapshot(initial)
    setDash(initial)
  }

  useEffect(() => {
    const abort = new AbortController()
    const transport = createConnectTransport({
      baseUrl: new URL(scope === "public" ? "/rpc" : "/private-rpc", window.location.origin).toString(),
    })
    const client =
      scope === "public" ? createClient(StatusService, transport) : createClient(PrivateStatusService, transport)

    async function run() {
      let backoff = 1000
      let first = true
      while (!abort.signal.aborted) {
        try {
          const stream = client.watchStatus({ dashboardKey: initial.key }, { signal: abort.signal })
          for await (const ev of stream) {
            setLive(true)
            backoff = 1000
            if (!first) {
              first = true
              router.refresh()
            }
            if (ev.event.case !== "endpointUpdate") continue
            const u = ev.event.value
            setDash((d) =>
              applyUpdate(d, u.key, {
                status: toStatus(u.status),
                success: u.success,
                checkedAt: u.checkedAt ? timestampDate(u.checkedAt).toISOString() : null,
                responseTimeMs: Number(u.responseTimeMs),
              }),
            )
          }
        } catch (err) {
          if (abort.signal.aborted) return
          // The session ended (signed out or revoked): re-render, which sends
          // the viewer to sign in, instead of retrying forever.
          if (ConnectError.from(err).code === Code.Unauthenticated) {
            router.refresh()
            return
          }
        }
        setLive(false)
        first = false
        await new Promise((r) => setTimeout(r, backoff))
        backoff = Math.min(backoff * 2, 30_000)
      }
    }
    run()
    return () => abort.abort()
  }, [initial.key, scope, router])

  const all = dash.sections.flatMap((s) => s.endpoints)
  // Without the toolbar there's no way to see or undo a filter from the URL,
  // so ignore it.
  const toolbar = all.length >= TOOLBAR_MIN_ENDPOINTS
  const q = toolbar ? query.trim().toLowerCase() : ""
  const f = toolbar ? filter : "all"
  const filtering = q !== "" || f !== "all"
  const sections = dash.sections
    .map((s, i) => ({ ...s, i, shown: s.endpoints.filter((e) => matchesFilter(e, f) && matchesQuery(e, s.title, q)) }))
    .filter((s) => s.shown.length > 0)
  // Shows an endpoint named in a maintenance notice: clears filters that hide
  // it, expands its section, then scrolls to it and highlights it.
  const reveal = (key: string) => {
    const s = dash.sections.find((s) => s.endpoints.some((e) => e.key === key))
    const e = s?.endpoints.find((e) => e.key === key)
    if (!s || !e) return
    if (!matchesFilter(e, f) || !matchesQuery(e, s.title, q)) {
      setQuery("")
      setFilter("all")
    }
    if (s.title && collapsed.has(s.title)) toggleSection(s.title)
    setHighlight((h) => ({ key, n: (h?.n ?? 0) + 1 }))
  }
  useEffect(() => {
    if (!highlight) return
    const row = document.querySelector(`.argus-endpoint[data-endpoint="${CSS.escape(highlight.key)}"]`)
    const smooth = !window.matchMedia("(prefers-reduced-motion: reduce)").matches
    row?.scrollIntoView({ behavior: smooth ? "smooth" : "auto", block: "center" })
    const t = setTimeout(() => setHighlight(null), HIGHLIGHT_MS)
    return () => clearTimeout(t)
  }, [highlight])
  const incidentOf = new Map<string, IncidentView>()
  for (const i of dash.incidents) {
    if (i.kind !== "incident" || (now !== null && !isOpen(i, now))) continue
    for (const e of i.endpoints) if (!incidentOf.has(e.key)) incidentOf.set(e.key, i)
  }
  const counts = {
    down: all.filter((e) => matchesFilter(e, "down")).length,
    unstable: all.filter((e) => matchesFilter(e, "unstable")).length,
  }

  return (
    <div className="argus-dashboard" data-dashboard={dash.key}>
      <OverallStatus
        endpoints={all}
        live={live}
        onReveal={reveal}
        onShowDown={toolbar ? () => setFilter("down") : undefined}
      />
      <IncidentBanners incidents={dash.incidents} linkBase={linkBase} now={now} endpoints={all} onSelect={reveal} />
      <MaintenanceNotices notices={dash.maintenance} endpoints={all} now={now} onSelect={reveal} />
      {tabs}
      {!toolbar && (
        <div className="argus-toolbar mb-4 flex flex-wrap items-center justify-between gap-3">
          {heading}
          <div className="flex flex-wrap items-center gap-2 sm:ml-auto">{controls}</div>
        </div>
      )}
      {toolbar && heading && <div className="mb-4">{heading}</div>}
      {toolbar && (
        <div className="argus-filters mb-6 flex flex-wrap items-center gap-2">
          <InputGroup className="argus-search min-w-full flex-1 sm:w-auto sm:min-w-48">
            <InputGroupAddon>
              <Search />
            </InputGroupAddon>
            <InputGroupInput
              type="search"
              value={query}
              onChange={(ev) => setQuery(ev.target.value)}
              placeholder="Search endpoints"
              aria-label="Search endpoints"
              // Hides the browser's own clear button, which ignores the theme.
              className="[&::-webkit-search-cancel-button]:appearance-none"
            />
            {query && (
              <InputGroupAddon align="inline-end">
                <InputGroupButton
                  size="icon-xs"
                  onClick={() => setQuery("")}
                  aria-label="Clear search"
                  className="argus-search-clear"
                >
                  <X />
                </InputGroupButton>
              </InputGroupAddon>
            )}
          </InputGroup>
          <ToggleGroup
            type="single"
            size="sm"
            variant="outline"
            value={filter}
            onValueChange={(v) => v && setFilter(v as Filter)}
            className="argus-status-filter"
          >
            <ToggleGroupItem value="all">All</ToggleGroupItem>
            <ToggleGroupItem value="down">Down{counts.down > 0 && ` (${counts.down})`}</ToggleGroupItem>
            <ToggleGroupItem value="unstable" title="Up now, but with failed checks in this range">
              Unstable{counts.unstable > 0 && ` (${counts.unstable})`}
            </ToggleGroupItem>
          </ToggleGroup>
          <div className="argus-toolbar flex flex-wrap items-center gap-2 max-sm:order-first sm:ml-auto">
            {controls}
          </div>
        </div>
      )}
      {sections.map((s) => {
        // Filtering shows every match, even inside collapsed sections.
        const open = !s.title || filtering || !collapsed.has(s.title)
        return (
          <Collapsible key={s.i} open={open} onOpenChange={() => toggleSection(s.title)} disabled={filtering} asChild>
            <section className="argus-section mb-6" data-section={s.title} data-collapsed={!open}>
              {s.title && <SectionHeader title={s.title} endpoints={s.endpoints} open={open} />}
              <CollapsibleContent>
                <Card className="py-0">
                  <ul className="argus-endpoints divide-y">
                    {s.shown.map((e) => (
                      <EndpointRow
                        key={highlight?.key === e.key ? `${e.key}:${highlight.n}` : e.key}
                        e={e}
                        now={now}
                        href={`${linkBase}/e/${e.key}?range=${range}`}
                        incident={incidentOf.get(e.key)}
                        linkBase={linkBase}
                        highlighted={highlight?.key === e.key}
                      />
                    ))}
                  </ul>
                </Card>
              </CollapsibleContent>
            </section>
          </Collapsible>
        )
      })}
      {all.length === 0 && (
        <p className="argus-empty py-12 text-center text-muted-foreground">No endpoints on this dashboard yet.</p>
      )}
      {all.length > 0 && sections.length === 0 && (
        <div className="argus-empty flex flex-col items-center gap-3 py-12 text-muted-foreground">
          No endpoints match.
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              setQuery("")
              setFilter("all")
            }}
          >
            Clear filters
          </Button>
        </div>
      )}
    </div>
  )
}

// Section title that collapses the section. While collapsed it still shows
// how many endpoints are up, so a hidden outage isn't missed.
function SectionHeader({ title, endpoints, open }: { title: string; endpoints: EndpointView[]; open: boolean }) {
  const down = endpoints.filter((e) => e.status === "down").length
  const up = endpoints.filter((e) => e.status === "up").length
  const paused = endpoints.filter((e) => e.status === "paused").length
  const maintenance = endpoints.filter((e) => e.status === "maintenance").length
  const counted = endpoints.length - paused - maintenance
  const status: Status =
    down > 0
      ? "down"
      : paused === endpoints.length
        ? "paused"
        : maintenance > 0
          ? "maintenance"
          : up === counted
            ? "up"
            : "unknown"
  return (
    <CollapsibleTrigger className="argus-section-title mb-2 flex w-full items-center gap-1.5 text-left text-xs font-medium tracking-wider text-muted-foreground uppercase hover:text-foreground disabled:hover:text-muted-foreground">
      <ChevronRight className={cn("size-3.5 shrink-0 transition-transform", open && "rotate-90")} />
      <span className="min-w-0 wrap-anywhere">{title}</span>
      {!open && (
        <span className="ml-auto flex shrink-0 items-center gap-2 tracking-normal whitespace-nowrap normal-case">
          <span className="argus-status-dot" data-status={status} />
          {status === "paused"
            ? "paused"
            : `${up}/${counted} up${maintenance > 0 ? ` · ${maintenance} in maintenance` : ""}`}
        </span>
      )}
    </CollapsibleTrigger>
  )
}

function applyUpdate(
  d: DashboardView,
  key: string,
  u: { status: Status; success: boolean; checkedAt: string | null; responseTimeMs: number },
): DashboardView {
  return {
    ...d,
    sections: d.sections.map((s) => ({
      ...s,
      endpoints: s.endpoints.map((e) => {
        if (e.key !== key) return e
        // Count the check into the newest bar so it moves without a reload.
        const history = e.history.slice()
        const last = history[history.length - 1]
        if (last && u.status === "maintenance") {
          // Maintenance checks are counted apart, like the rollups.
          history[history.length - 1] = { ...last, maintenance: last.maintenance + 1 }
        } else if (last) {
          const rt = u.success
            ? {
                successes: last.successes + 1,
                avgMs: (last.avgMs * last.successes + u.responseTimeMs) / (last.successes + 1),
                minMs: last.successes ? Math.min(last.minMs, u.responseTimeMs) : u.responseTimeMs,
                maxMs: Math.max(last.maxMs, u.responseTimeMs),
              }
            : {}
          // Response times only count successful checks, like the rollups.
          history[history.length - 1] = { ...last, checks: last.checks + 1, ...rt }
        }
        return { ...e, status: u.status, lastCheckedAt: u.checkedAt, lastResponseTimeMs: u.responseTimeMs, history }
      }),
    })),
  }
}

// Up to this many affected endpoints are named in the overall banner, each
// revealing its row. Past that, the count turns on the "down" filter.
const NAMED_MAX = 2

function OverallStatus({
  endpoints,
  live,
  onReveal,
  onShowDown,
}: {
  endpoints: EndpointView[]
  live: boolean
  onReveal: (key: string) => void
  // Unset when the dashboard has no status filter.
  onShowDown?: () => void
}) {
  const down = endpoints.filter((e) => e.status === "down")
  const maintenance = endpoints.filter((e) => e.status === "maintenance")
  let state: "operational" | "degraded" | "outage" | "paused" | "maintenance" = "operational"
  let text: React.ReactNode = "All systems operational"
  if (endpoints.length > 0 && endpoints.every((e) => e.status === "paused")) {
    state = "paused"
    text = "Monitoring paused"
  } else if (down.length > 0 && (down.length === endpoints.length || down.length > endpoints.length / 2)) {
    state = "outage"
    text = onShowDown ? <OverallButton onClick={onShowDown}>Major outage</OverallButton> : "Major outage"
  } else if (down.length > 0) {
    state = "degraded"
    const count = `${down.length} services down`
    text =
      down.length <= NAMED_MAX ? (
        <Named endpoints={down} verb="down" onReveal={onReveal} />
      ) : onShowDown ? (
        <OverallButton onClick={onShowDown}>{count}</OverallButton>
      ) : (
        count
      )
  } else if (maintenance.length > 0) {
    state = "maintenance"
    text = endpoints.every((e) => e.status === "maintenance" || e.status === "paused") ? (
      "Under maintenance"
    ) : maintenance.length <= NAMED_MAX ? (
      <Named endpoints={maintenance} verb="under maintenance" onReveal={onReveal} />
    ) : (
      `${maintenance.length} services under maintenance`
    )
  }
  return (
    <div
      className="argus-overall mb-6 flex items-center justify-between rounded-xl px-5 py-4 font-semibold"
      data-state={state}
    >
      <span className="argus-overall-text">{text}</span>
      <span
        className="argus-live flex items-center gap-1.5 text-xs font-medium opacity-90"
        data-live={live}
        title={live ? "Status changes appear without reloading" : "Reconnecting…"}
      >
        <span className={cn("size-2 rounded-full bg-current", live ? "animate-pulse" : "opacity-50")} />
        {live ? "Live updates" : "Reconnecting…"}
      </span>
    </div>
  )
}

// "API is down", "API and Web are under maintenance", with each name
// revealing its row.
function Named({
  endpoints,
  verb,
  onReveal,
}: {
  endpoints: EndpointView[]
  verb: string
  onReveal: (key: string) => void
}) {
  return (
    <>
      {endpoints.map((e, i) => (
        <span key={e.key}>
          {i > 0 && " and "}
          <OverallButton onClick={() => onReveal(e.key)}>{e.name}</OverallButton>
        </span>
      ))}
      {endpoints.length === 1 ? " is " : " are "}
      {verb}
    </>
  )
}

function OverallButton({ onClick, children }: { onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="argus-overall-link wrap-anywhere underline decoration-current/40 underline-offset-4 hover:decoration-current"
    >
      {children}
    </button>
  )
}

function EndpointRow({
  e,
  now,
  href,
  incident,
  linkBase,
  highlighted,
}: {
  e: EndpointView
  now: number | null
  href: string
  // The newest open incident that affects it.
  incident?: IncidentView
  linkBase: string
  highlighted: boolean
}) {
  const checks = e.history.reduce((n, b) => n + b.checks, 0)
  return (
    <li
      className="argus-endpoint px-4 py-3.5"
      data-status={e.status}
      data-endpoint={e.key}
      data-highlighted={highlighted || undefined}
    >
      <div className="argus-endpoint-head mb-2 flex items-center gap-2.5">
        <span className="argus-status-dot" data-status={e.status} aria-label={e.status} />
        <Link href={href} className="argus-endpoint-name min-w-0 font-medium wrap-anywhere hover:underline">
          {e.name}
        </Link>
        {incident && (
          <Badge asChild variant="destructive" className="argus-endpoint-incident">
            <Link href={incidentHref(linkBase, incident.id)} title={incident.title}>
              Incident
            </Link>
          </Badge>
        )}
        <span className="argus-endpoint-meta ml-auto hidden shrink-0 text-xs whitespace-nowrap text-muted-foreground sm:inline">
          {(e.status === "up" || e.status === "down") && <span>{e.lastResponseTimeMs} ms · </span>}
          {now !== null && <span>{formatAgo(e.lastCheckedAt, now)}</span>}
        </span>
        <span className="argus-uptime min-w-16 text-right text-sm tabular-nums max-sm:ml-auto">
          {formatUptime(e.uptime, checks)}
        </span>
      </div>
      {e.description && (
        <p className="argus-endpoint-description -mt-1 mb-2 text-xs wrap-anywhere text-muted-foreground">
          {e.description}
        </p>
      )}
      <HistoryBars history={e.history} />
    </li>
  )
}
