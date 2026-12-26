import { Code, ConnectError } from "@connectrpc/connect"
import { connection, NextResponse, type NextRequest } from "next/server"
import * as client from "openid-client"
import { env } from "@/lib/env"
import { groupsClaimValue, groupsFrom, oidcAllowed, oidcConfig, OIDC_FLOW_COOKIE } from "@/lib/oidc"
import { requestOrigin, safeNext } from "@/lib/origin"
import { createSession, sessionCookieOptions, SESSION_COOKIE } from "@/lib/session"

export async function GET(req: NextRequest) {
  await connection()
  const o = env.oidc()
  if (!o) return new Response("OIDC is not configured", { status: 404 })
  const origin = requestOrigin(req)

  let flow: { verifier: string; state: string; next: string }
  try {
    flow = JSON.parse(req.cookies.get(OIDC_FLOW_COOKIE)?.value ?? "")
  } catch {
    return NextResponse.redirect(new URL("/auth/login?error=expired", origin))
  }

  const config = await oidcConfig()
  // The URL the provider redirected to, as the browser saw it.
  const current = new URL(req.nextUrl.pathname + req.nextUrl.search, origin)
  let claims: Record<string, unknown>
  let groupsValue: unknown
  try {
    const tokens = await client.authorizationCodeGrant(config, current, {
      pkceCodeVerifier: flow.verifier,
      expectedState: flow.state,
    })
    claims = { ...(tokens.claims() ?? {}) }
    groupsValue = groupsClaimValue(claims, o.groupsClaim)
    // Some providers only put groups in userinfo. The groups are read from
    // userinfo itself, because the shallow merge below would let an ID token
    // claim such as resource_access replace the userinfo object of that name.
    if (groupsValue === undefined && claims.sub) {
      const info = await client.fetchUserInfo(config, tokens.access_token, String(claims.sub))
      groupsValue = groupsClaimValue(info, o.groupsClaim)
      claims = { ...info, ...claims }
    }
  } catch (err) {
    console.error("oidc callback failed", err)
    return NextResponse.redirect(new URL("/auth/login?error=oidc", origin))
  }

  const groups = groupsFrom(groupsValue)
  const name = String(claims.name ?? claims.preferred_username ?? claims.email ?? claims.sub)

  if (!oidcAllowed(o, groups, claims)) {
    console.warn("oidc sign-in denied: not in ARGUS_OIDC_ALLOWED_GROUPS/DOMAINS", { sub: claims.sub, groups })
    const res = NextResponse.redirect(new URL("/auth/login?error=forbidden", origin))
    res.cookies.delete({ name: OIDC_FLOW_COOKIE, path: "/auth" })
    return res
  }

  let session: Awaited<ReturnType<typeof createSession>>
  try {
    session = await createSession(
      {
        sub: `oidc:${claims.sub}`,
        name,
        groups,
        // Unverified emails could be any address, so they'd only mislead.
        email: claims.email_verified === true && typeof claims.email === "string" ? claims.email : undefined,
        username: typeof claims.preferred_username === "string" ? claims.preferred_username : undefined,
      },
      req.headers,
    )
  } catch (err) {
    if (!(err instanceof ConnectError && err.code === Code.PermissionDenied)) throw err
    const res = NextResponse.redirect(new URL("/auth/login?error=blocked", origin))
    res.cookies.delete({ name: OIDC_FLOW_COOKIE, path: "/auth" })
    return res
  }

  const res = NextResponse.redirect(new URL(safeNext(flow.next), origin))
  res.cookies.set(SESSION_COOKIE, session.value, sessionCookieOptions(origin.startsWith("https://"), session.expires))
  res.cookies.delete({ name: OIDC_FLOW_COOKIE, path: "/auth" })
  return res
}
