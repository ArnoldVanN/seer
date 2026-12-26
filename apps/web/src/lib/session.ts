import "server-only"
import { createHash } from "node:crypto"
import { timestampDate } from "@bufbuild/protobuf/wkt"
import { Code, ConnectError } from "@connectrpc/connect"
import { EncryptJWT, jwtDecrypt } from "jose"
import { cookies } from "next/headers"
import { redirect } from "next/navigation"
import { cache } from "react"
import { sessionClient } from "./api"
import type { Role } from "./roles"
import { env } from "./env"
import { clientAddress } from "./origin"

// Sessions are stored in the Go API's database, so signing out revokes them
// permanently.
// The cookie holds only the session's ID, encrypted so a cookie we didn't
// issue is rejected without asking the API.

export type Viewer = {
  // The session ID, which private API tokens carry. The API reads the
  // viewer's groups from the session, not from the token.
  sid: string
  sub: string
  name: string
  groups: string[]
  role: Role
}

export const SESSION_COOKIE = "argus_session"

function key(): Uint8Array {
  return createHash("sha256").update(env.sessionSecret()).digest()
}

async function seal(sid: string, expires: Date): Promise<string> {
  return new EncryptJWT({ sid })
    .setProtectedHeader({ alg: "dir", enc: "A256GCM" })
    .setIssuedAt()
    .setExpirationTime(expires)
    .encrypt(key())
}

// The session ID in a cookie, or null for a missing or foreign one.
export async function sessionId(cookie: string | undefined): Promise<string | null> {
  if (!cookie) return null
  try {
    const { payload } = await jwtDecrypt(cookie, key())
    return typeof payload.sid === "string" ? payload.sid : null
  } catch {
    return null
  }
}

// Starts a session for a signed-in user and returns the cookie value and when
// it expires, which the API's server.sessionTtl decides. Email and username
// are stored so an admin can tell who a session belongs to. Pass email only
// when the provider verified it.
export async function createSession(
  user: { sub: string; name: string; groups: string[]; email?: string; username?: string },
  headers: Headers,
): Promise<{ value: string; expires: Date }> {
  const { id, session } = await sessionClient().createSession({
    subject: user.sub,
    name: user.name,
    groups: user.groups,
    email: user.email ?? "",
    username: user.username ?? "",
    userAgent: headers.get("user-agent") ?? "",
    ip: clientAddress(headers),
  })
  if (!session?.expiresAt) throw new Error("the API returned a session without an expiry")
  const expires = timestampDate(session.expiresAt)
  return { value: await seal(id, expires), expires }
}

// Revokes the session a cookie names. An unknown session is not an error.
export async function revokeSession(cookie: string | undefined) {
  const id = await sessionId(cookie)
  if (id) await sessionClient().revokeSession({ id })
}

// maxAge, not expires, so a browser with a wrong clock still keeps the cookie
// for the session's length.
export const sessionCookieOptions = (secure: boolean, expires: Date) => ({
  httpOnly: true,
  sameSite: "lax" as const,
  secure,
  path: "/",
  maxAge: Math.max(0, Math.floor((expires.getTime() - Date.now()) / 1000)),
})

// The signed-in viewer, or null when signed out or the session expired or was
// revoked. Cached per request, since the header and the page both ask.
export const getViewer = cache(async (): Promise<Viewer | null> => {
  const sid = await sessionId((await cookies()).get(SESSION_COOKIE)?.value)
  if (!sid) return null
  try {
    const { session, role } = await sessionClient().getSession({ id: sid })
    if (!session) return null
    return { sid, sub: session.subject, name: session.name, groups: session.groups, role }
  } catch (err) {
    if (err instanceof ConnectError && err.code === Code.NotFound) return null
    throw err
  }
})

// For private pages: the signed-in viewer, or a redirect to login.
export async function requireViewer(next: string): Promise<Viewer> {
  const v = await getViewer()
  if (!v) redirect(`/auth/login?next=${encodeURIComponent(next)}`)
  return v
}

// For pages behind a role: the viewer, or null when their role doesn't
// allow the page. Signed-out viewers are redirected to the login page.
export async function requireViewerWith(next: string, allowed: (role: Role) => boolean): Promise<Viewer | null> {
  const viewer = await requireViewer(next)
  return allowed(viewer.role) ? viewer : null
}

// For actions behind a role: the viewer, or null when signed out or their
// role doesn't allow the action.
export async function viewerWith(allowed: (role: Role) => boolean): Promise<Viewer | null> {
  const viewer = await getViewer()
  return viewer && allowed(viewer.role) ? viewer : null
}
