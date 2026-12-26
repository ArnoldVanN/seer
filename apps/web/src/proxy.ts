import { NextResponse, type NextRequest } from "next/server"
import { isUnder, PRIVATE_ROUTE, privateBase } from "./lib/routing"
import { siteAccess } from "./lib/site-lookup"

// Routes the private path prefix (/internal/...) to app/private-view, on
// whichever site the request is for, using the site's config:
//   - a site with no private dashboards has no private area and returns 404
//   - on a private site everything is private, so other paths are redirected
//     under the prefix
//   - a public-only site serves neither the private prefix nor sign-in, and
//     returns 404 for both
// Pages check the session themselves. This only redirects early when there's
// no session cookie at all.

const MANAGEMENT = ["/config", "/users", "/audit"]

const SHARED = ["/rpc", "/custom.css", "/healthz", "/badge", "/push"]

// Shared too, except on a public-only site.
const SIGN_IN = ["/auth", "/private-rpc"]

// Any path no route matches, so Next renders the not-found page with a 404.
const NOT_FOUND = "/_argus/not-found"

export async function proxy(req: NextRequest) {
  const { pathname, search } = req.nextUrl
  const prefix = privateBase()

  // The private route tree is only reachable through the rewrite below.
  if (isUnder(pathname, PRIVATE_ROUTE)) {
    return new NextResponse("Not found", { status: 404 })
  }
  if (SHARED.some((p) => isUnder(pathname, p))) {
    return NextResponse.next()
  }

  // Null when the API is unreachable: continue and let the page report the
  // error.
  const site = await siteAccess(requestHost(req))
  if (SIGN_IN.some((p) => isUnder(pathname, p))) {
    return site?.publicOnly ? NextResponse.rewrite(new URL(NOT_FOUND, req.url)) : NextResponse.next()
  }
  const isPrivatePath = isUnder(pathname, prefix)

  if (!isPrivatePath) {
    if (!site?.private) return NextResponse.next()
    const url = req.nextUrl.clone()
    url.pathname = prefix + (pathname === "/" ? "" : pathname)
    return NextResponse.redirect(url)
  }
  if (site?.publicOnly) {
    return NextResponse.rewrite(new URL(NOT_FOUND, req.url))
  }
  // The config editor, user management and the audit log aren't dashboards,
  // so they're served even on sites without private dashboards. Their pages
  // check the session themselves.
  const isManagement = MANAGEMENT.some((p) => isUnder(pathname, prefix + p))
  if (site && !site.private && !site.hasPrivate && !isManagement) {
    return NextResponse.rewrite(new URL(NOT_FOUND, req.url))
  }

  if (!req.cookies.has("argus_session")) {
    const login = new URL("/auth/login", req.url)
    login.searchParams.set("next", pathname + search)
    return NextResponse.redirect(login)
  }
  const rest = pathname.slice(prefix.length) || "/"
  const url = req.nextUrl.clone()
  url.pathname = PRIVATE_ROUTE + (rest === "/" ? "" : rest)
  return NextResponse.rewrite(url)
}

// Normalized like the API does, so the lookup cache has one entry per site
// hostname.
function requestHost(req: NextRequest): string {
  const raw = req.headers.get("x-forwarded-host")?.split(",")[0] || req.headers.get("host") || ""
  return raw.trim().toLowerCase().replace(/:\d+$/, "")
}

export const config = {
  // Skips Next's assets and files from public/ (logos, icons), which must load
  // on the private host too.
  matcher: ["/((?!_next/static|_next/image|.*\\.(?:svg|png|jpe?g|gif|webp|ico|txt|xml)$).*)"],
}
