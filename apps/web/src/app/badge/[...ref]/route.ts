import type { NextRequest } from "next/server"
import { connection } from "next/server"
import { refFromSegments } from "@/lib/refs"
import { jsonBadge, statusBadge, uptimeBadge } from "../badges"

// /badge/<ref> is the status badge, /badge/<ref>/uptime the uptime badge and
// /badge/<ref>/json both as JSON. A trailing uptime or json segment always
// names the badge, so /badge/acme/uptime is the uptime badge of endpoint
// acme. For the status badge of site acme's endpoint uptime, use
// /badge/uptime on the site's host.
export async function GET(req: NextRequest, ctx: RouteContext<"/badge/[...ref]">) {
  await connection()
  const segments = (await ctx.params).ref
  const last = segments.at(-1)
  if (segments.length > 1 && (last === "uptime" || last === "json")) {
    const ref = refFromSegments(segments.slice(0, -1))
    return last === "uptime" ? uptimeBadge(req, ref) : jsonBadge(req, ref)
  }
  return statusBadge(req, refFromSegments(segments))
}
