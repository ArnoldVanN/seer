import type { NextRequest } from "next/server"
import { connection } from "next/server"
import { getBadgeEndpoint, requestHost } from "@/lib/data"
import { DEFAULT_RANGE, parseRange } from "@/lib/types"

// Status and uptime over ?range= as JSON, for sites that draw their own status
// UI. Same visibility as the SVG badges. uptime is a 0-1 fraction, null when
// there were no checks in the range.
export async function GET(req: NextRequest, ctx: RouteContext<"/badge/[key]/json">) {
  await connection()
  const { key } = await ctx.params
  const range = parseRange(req.nextUrl.searchParams.get("range") ?? undefined) ?? DEFAULT_RANGE
  const e = await getBadgeEndpoint(await requestHost(), key, range)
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
