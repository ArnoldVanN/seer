import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt"
import {
  HistoryRange,
  IncidentKind,
  IncidentStatus,
  Status,
  Visibility,
  type Dashboard,
  type DashboardSummary as PbSummary,
  type Endpoint,
  type Incident,
  type Link,
  type MaintenanceNotice,
  type Result,
} from "@argus/protos/common"
import {
  DEFAULT_RANGE,
  type DashboardSummary,
  type DashboardView,
  type EndpointView,
  type IncidentStatus as IncidentStatusView,
  type IncidentView,
  type LinkView,
  type MaintenanceView,
  type Range,
  type ResultView,
  type Status as StatusView,
} from "./types"

const HISTORY_RANGES: Record<Range, HistoryRange> = {
  "24h": HistoryRange.HISTORY_RANGE_24H,
  "7d": HistoryRange.HISTORY_RANGE_7D,
  "30d": HistoryRange.HISTORY_RANGE_30D,
  "90d": HistoryRange.HISTORY_RANGE_90D,
  "1y": HistoryRange.HISTORY_RANGE_1Y,
}

// Undefined leaves it to the server: the dashboard's default range.
export function toRange(r: Range | undefined): HistoryRange {
  return r ? HISTORY_RANGES[r] : HistoryRange.HISTORY_RANGE_UNSPECIFIED
}

export function fromRange(r: HistoryRange): Range {
  return (Object.keys(HISTORY_RANGES) as Range[]).find((k) => HISTORY_RANGES[k] === r) ?? DEFAULT_RANGE
}

export const toLinks = (ls: Link[]): LinkView[] => ls.map((l) => ({ name: l.name, url: l.url }))

export function toStatus(s: Status): StatusView {
  if (s === Status.UP) return "up"
  if (s === Status.DOWN) return "down"
  if (s === Status.PAUSED) return "paused"
  if (s === Status.MAINTENANCE) return "maintenance"
  return "unknown"
}

const iso = (t?: Timestamp) => (t ? timestampDate(t).toISOString() : null)

export function toEndpoint(e: Endpoint): EndpointView {
  return {
    key: e.key,
    name: e.name,
    description: e.description,
    links: toLinks(e.links),
    status: toStatus(e.status),
    lastCheckedAt: iso(e.lastCheckedAt),
    lastResponseTimeMs: Number(e.lastResponseTimeMs),
    uptime: e.uptime,
    history: e.history.map((b) => ({
      start: iso(b.start) ?? "",
      checks: Number(b.checks),
      successes: Number(b.successes),
      maintenance: Number(b.maintenance),
      avgMs: b.avgResponseTimeMs,
      minMs: Number(b.minResponseTimeMs),
      maxMs: Number(b.maxResponseTimeMs),
    })),
  }
}

const vis = (v: Visibility) => (v === Visibility.PRIVATE ? "private" : "public")

export function toDashboard(d: Dashboard): DashboardView {
  return {
    key: d.key,
    title: d.title,
    visibility: vis(d.visibility),
    description: d.description,
    range: fromRange(d.historyRange),
    sections: d.sections.map((s) => ({ title: s.title, endpoints: s.endpoints.map(toEndpoint) })),
    customCss: d.customCss,
    maintenance: d.maintenance.map(toMaintenance),
    incidents: d.incidents.map(toIncident),
  }
}

const INCIDENT_STATUSES: Record<IncidentStatusView, IncidentStatus> = {
  investigating: IncidentStatus.INVESTIGATING,
  identified: IncidentStatus.IDENTIFIED,
  monitoring: IncidentStatus.MONITORING,
  resolved: IncidentStatus.RESOLVED,
}

export function toIncidentStatus(s: IncidentStatus): IncidentStatusView | null {
  return (Object.keys(INCIDENT_STATUSES) as IncidentStatusView[]).find((k) => INCIDENT_STATUSES[k] === s) ?? null
}

export function fromIncidentStatus(s: IncidentStatusView | null): IncidentStatus {
  return s ? INCIDENT_STATUSES[s] : IncidentStatus.UNSPECIFIED
}

export const toIncidentKind = (k: IncidentKind) => (k === IncidentKind.ANNOUNCEMENT ? "announcement" : "incident")

// The fields status pages and the editor share. The admin API's incident
// has the same ones.
export function toIncident(
  i: Pick<Incident, "id" | "kind" | "title" | "status" | "startedAt" | "resolvedAt" | "endsAt" | "updates"> & {
    endpoints?: Incident["endpoints"]
  },
): IncidentView {
  return {
    id: String(i.id),
    kind: toIncidentKind(i.kind),
    title: i.title,
    status: toIncidentStatus(i.status),
    startedAt: iso(i.startedAt) ?? "",
    resolvedAt: iso(i.resolvedAt),
    endsAt: iso(i.endsAt),
    endpoints: (i.endpoints ?? []).map((e) => ({ key: e.key, name: e.name, enabled: e.enabled })),
    updates: i.updates.map((u) => ({
      id: String(u.id),
      status: toIncidentStatus(u.status),
      message: u.message,
      postedAt: iso(u.postedAt) ?? "",
    })),
  }
}

export function toMaintenance(m: MaintenanceNotice): MaintenanceView {
  return {
    key: m.key,
    title: m.title,
    description: m.description,
    start: iso(m.start) ?? "",
    end: iso(m.end),
    endpointKeys: m.endpointKeys,
  }
}

export function toSummary(d: PbSummary): DashboardSummary {
  return { key: d.key, title: d.title, visibility: vis(d.visibility) }
}

export function toResult(r: Result): ResultView {
  return {
    checkedAt: iso(r.checkedAt) ?? "",
    success: r.success,
    responseTimeMs: Number(r.responseTimeMs),
    error: r.error,
    maintenance: r.maintenance,
  }
}
