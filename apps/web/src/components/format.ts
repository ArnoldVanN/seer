export function formatUptime(u: number, checks: number): string {
  if (checks === 0) return "—"
  const pct = u * 100
  return pct === 100 ? "100%" : `${pct.toFixed(pct >= 99 ? 3 : 2)}%`
}

export function formatAgo(iso: string | null, now: number): string {
  if (!iso) return "never"
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000))
  if (s < 60) return `${s}s ago`
  if (s < 3600) return `${Math.floor(s / 60)}m ago`
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`
  return `${Math.floor(s / 86400)}d ago`
}

const DAY_MS = 86_400_000

// Bucket length of a history series, from its first two buckets.
export function bucketMs(history: { start: string }[]): number {
  return history.length > 1 ? Date.parse(history[1].start) - Date.parse(history[0].start) : DAY_MS
}

// The span a bucket covers, e.g. "Oct 29, 08:00 – 12:00 UTC",
// "Oct 28, 20:00 – Oct 29, 04:00 UTC" or "Oct 28 – Oct 29, 2026". A fixed
// locale, not the viewer's: these render on the server and hydrate in the
// browser, and a locale difference would make the markup mismatch.
export function formatBucket(iso: string, span: number): string {
  const start = new Date(iso)
  const end = new Date(start.getTime() + span)
  const date = (d: Date, year?: boolean) =>
    d.toLocaleDateString("en-US", {
      month: "short",
      day: "numeric",
      year: year ? "numeric" : undefined,
      timeZone: "UTC",
    })
  if (span % DAY_MS === 0 && start.getTime() % DAY_MS === 0) {
    if (span === DAY_MS) return date(start, true)
    return `${date(start)} – ${date(new Date(end.getTime() - DAY_MS), true)}`
  }
  const time = (d: Date) =>
    d.toLocaleTimeString("en-US", { hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone: "UTC" })
  const sameDay = Math.floor(start.getTime() / DAY_MS) === Math.floor((end.getTime() - 1) / DAY_MS)
  return sameDay
    ? `${date(start)}, ${time(start)} – ${time(end)} UTC`
    : `${date(start)}, ${time(start)} – ${date(end)}, ${time(end)} UTC`
}

// A maintenance window's span, e.g. "Dec 10, 22:00 – 23:00 UTC",
// "Dec 10, 22:00 – Dec 11, 02:00 UTC" or "From Dec 10, 22:00 UTC" while it
// has no planned end.
export function formatWindow(start: string, end: string | null): string {
  const date = (d: Date) => d.toLocaleDateString("en-US", { month: "short", day: "numeric", timeZone: "UTC" })
  const time = (d: Date) =>
    d.toLocaleTimeString("en-US", { hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone: "UTC" })
  const s = new Date(start)
  if (!end) return `From ${date(s)}, ${time(s)} UTC`
  const e = new Date(end)
  return date(s) === date(new Date(e.getTime() - 1))
    ? `${date(s)}, ${time(s)} – ${time(e)} UTC`
    : `${date(s)}, ${time(s)} – ${date(e)}, ${time(e)} UTC`
}

// A moment, e.g. "Dec 12, 2026, 20:37 UTC". A fixed locale and time zone, for
// the same reason as formatBucket.
export function formatInstant(iso: string): string {
  const d = new Date(iso)
  const date = d.toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric", timeZone: "UTC" })
  const time = d.toLocaleTimeString("en-US", { hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone: "UTC" })
  return `${date}, ${time} UTC`
}
