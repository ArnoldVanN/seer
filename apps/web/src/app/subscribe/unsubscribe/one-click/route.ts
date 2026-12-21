import type { NextRequest } from "next/server"
import { publicClient } from "@/lib/api"

// RFC 8058 one-click unsubscribe: mail clients POST here from the
// List-Unsubscribe header of an update email, with no cookies or page.
export async function POST(req: NextRequest) {
  const token = req.nextUrl.searchParams.get("token")
  if (!token) return new Response("token is required", { status: 400 })
  const host = req.headers.get("x-forwarded-host")?.split(",")[0]?.trim() || req.headers.get("host") || ""
  await publicClient({ host }).unsubscribe({ token })
  return new Response("Unsubscribed")
}
