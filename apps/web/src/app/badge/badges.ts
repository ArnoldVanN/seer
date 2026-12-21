import type { NextRequest } from "next/server"
import { formatUptime } from "@/components/format"
import { BADGE_COLORS, badgeResponse, notFoundBadge, renderBadge } from "@/lib/badge"
import { getBadgeEndpoint, requestHost } from "@/lib/data"
import { DEFAULT_RANGE, parseRange } from "@/lib/types"

// The endpoint's current status. ?label= replaces the endpoint name.
export async function statusBadge(req: NextRequest, ref: string): Promise<Response> {
  const label = req.nextUrl.searchParams.get("label")
  // The shortest range: only the status is needed, not the history.
  const e = await getBadgeEndpoint(await requestHost(), ref, "24h")
  if (!e) return notFoundBadge(label ?? "status")
  return badgeResponse(renderBadge(label ?? e.name, e.status, BADGE_COLORS[e.status]))
}

// Uptime over ?range= (the endpoint page's default when unset). ?label=
// replaces "uptime <range>".
export async function uptimeBadge(req: NextRequest, ref: string): Promise<Response> {
  const q = req.nextUrl.searchParams
  const range = parseRange(q.get("range") ?? undefined) ?? DEFAULT_RANGE
  const label = q.get("label") ?? `uptime ${range}`
  const e = await getBadgeEndpoint(await requestHost(), ref, range)
  if (!e) return notFoundBadge(label)
  const checks = e.history.reduce((n, b) => n + b.checks, 0)
  return badgeResponse(
    renderBadge(label, checks ? formatUptime(e.uptime, checks) : "no data", uptimeColor(e.uptime, checks)),
  )
}

function uptimeColor(u: number, checks: number): string {
  if (checks === 0) return BADGE_COLORS.unknown
  if (u >= 0.999) return BADGE_COLORS.up
  if (u >= 0.99) return BADGE_COLORS.partial
  return BADGE_COLORS.down
}

// Status and uptime over ?range= as JSON, for sites that draw their own status
// UI. Same visibility as the SVG badges. uptime is a 0-1 fraction, null when
// there were no checks in the range.
export async function jsonBadge(req: NextRequest, ref: string): Promise<Response> {
  const range = parseRange(req.nextUrl.searchParams.get("range") ?? undefined) ?? DEFAULT_RANGE
  const e = await getBadgeEndpoint(await requestHost(), ref, range)
  if (!e) return json({ error: "not found" }, 404)
  const checks = e.history.reduce((n, b) => n + b.checks, 0)
  return json({
    key: e.key,
    name: e.name,
    status: e.status,
    uptime: checks ? e.uptime : null,
    range,
  })
}

function json(body: unknown, status = 200): Response {
  return Response.json(body, {
    status,
    headers: {
      "access-control-allow-origin": "*",
      "cache-control": "public, max-age=30",
    },
  })
}
