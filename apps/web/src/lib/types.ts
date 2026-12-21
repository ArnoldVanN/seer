// Plain view models handed to client components. Protobuf messages carry
// bigints and class-like metadata, so pages convert them first.

export type Status = "up" | "down" | "unknown" | "paused" | "maintenance"

// Response times (avgMs, minMs, maxMs) cover successful checks only, and are
// 0 when there were none. Checks during maintenance are counted apart and
// left out of checks and successes.
export type Bucket = {
  start: string
  checks: number
  successes: number
  maintenance: number
  avgMs: number
  minMs: number
  maxMs: number
}

export type LinkView = { name: string; url: string }

export type EndpointView = {
  key: string
  name: string
  description: string
  links: LinkView[]
  status: Status
  lastCheckedAt: string | null
  lastResponseTimeMs: number
  uptime: number
  history: Bucket[]
}

export type DashboardView = {
  key: string
  title: string
  visibility: "public" | "private"
  description: string
  // The range the history covers: the requested one or the dashboard's default.
  range: Range
  // An untitled section has an empty title.
  sections: { title: string; endpoints: EndpointView[] }[]
  // The dashboard's own CSS from config, if any.
  customCss: string
  maintenance: MaintenanceView[]
  incidents: IncidentView[]
}

export const INCIDENT_STATUSES = ["investigating", "identified", "monitoring", "resolved"] as const
export type IncidentStatus = (typeof INCIDENT_STATUSES)[number]

export type StatusUpdateView = {
  id: string
  // Null on an announcement's updates, except the one that ends it.
  status: IncidentStatus | null
  message: string
  postedAt: string
}

// An incident or announcement, as a status page shows it.
export type IncidentView = {
  id: string
  kind: "incident" | "announcement"
  title: string
  status: IncidentStatus | null
  startedAt: string
  resolvedAt: string | null
  endsAt: string | null
  // The affected endpoints the viewer can see.
  endpoints: { key: string; name: string; enabled: boolean }[]
  // Newest first.
  updates: StatusUpdateView[]
}

// One occurrence of a maintenance window, in progress or upcoming.
export type MaintenanceView = {
  key: string
  title: string
  description: string
  start: string
  // Null while it has no planned end.
  end: string | null
  endpointKeys: string[]
}

export type DashboardSummary = {
  key: string
  title: string
  visibility: "public" | "private"
}

export type ResultView = {
  checkedAt: string
  success: boolean
  responseTimeMs: number
  error: string
  maintenance: boolean
}

export type SiteView = {
  // Which site of the deployment this is (Config.sites).
  key: string
  title: string
  description: string
  // Resolved logos: null when hidden with logo: none.
  logo: { light: string; dark: string } | null
  faviconUrl: string
  // Logo link target; empty means the status page itself.
  homeUrl: string
  footer: string
  footerLinks: LinkView[]
  hidePoweredBy: boolean
  // Everything on the site needs sign-in.
  private: boolean
  // At least one private dashboard is served under the private path prefix.
  hasPrivate: boolean
  // The site's hosts serve no sign-in, private area or config editor.
  publicOnly: boolean
  // Visitors can subscribe to incident updates by email.
  emailSubscribers: boolean
}

export const RANGES = ["24h", "7d", "30d", "90d", "1y"] as const
export type Range = (typeof RANGES)[number]

// Where nothing else picks one, e.g. an endpoint's own page.
export const DEFAULT_RANGE: Range = "90d"

// Undefined when the URL doesn't pick a range, so a dashboard's own default applies.
export function parseRange(v: string | string[] | undefined): Range | undefined {
  return RANGES.includes(v as Range) ? (v as Range) : undefined
}
