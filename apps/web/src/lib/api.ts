import "server-only"
import { createClient, type Interceptor } from "@connectrpc/connect"
import { createConnectTransport } from "@connectrpc/connect-node"
import { AdminService } from "@seer/protos/admin"
import { AuditService } from "@seer/protos/audit"
import { GitOpsService } from "@seer/protos/gitops"
import { IncidentService } from "@seer/protos/incidents"
import { SecretService } from "@seer/protos/secrets"
import { SubscriberService } from "@seer/protos/subscribers"
import { UserService } from "@seer/protos/users"
import { StatusService } from "@seer/protos/public"
import { PrivateStatusService } from "@seer/protos/private"
import { SessionService } from "@seer/protos/sessions"
import { env } from "./env"
import { mintInternalToken, mintWebToken } from "./token"

// The viewer's session ID, which is all private calls need.
type Viewer = { sid: string }

// Without a deadline a stalled API would hang page renders.
const TIMEOUT_MS = 10_000

// Which site a call is for: its key once known, or the hostname to resolve
// it from. The Go API scopes dashboards to that site.
export type SiteRef = { key: string } | { host: string }

// client is the visitor's address, which the API limits Subscribe by.
function siteHeaders(site: SiteRef, client?: string): Interceptor {
  return (next) => async (req) => {
    if ("key" in site) req.header.set("X-Seer-Site", site.key)
    else req.header.set("X-Forwarded-Host", site.host)
    if (client) req.header.set("X-Forwarded-For", client)
    return next(req)
  }
}

export function publicClient(site: SiteRef, client?: string) {
  return createClient(
    StatusService,
    createConnectTransport({
      baseUrl: env.publicApiUrl(),
      httpVersion: "1.1",
      useHttpGet: true,
      defaultTimeoutMs: TIMEOUT_MS,
      interceptors: [siteHeaders(site, client)],
    }),
  )
}

export function privateClient(viewer: Viewer, site: SiteRef) {
  const auth: Interceptor = (next) => async (req) => {
    req.header.set("Authorization", `Bearer ${await mintInternalToken(viewer.sid)}`)
    return next(req)
  }
  return createClient(
    PrivateStatusService,
    createConnectTransport({
      baseUrl: env.privateApiUrl(),
      httpVersion: "1.1",
      useHttpGet: true,
      defaultTimeoutMs: TIMEOUT_MS,
      interceptors: [auth, siteHeaders(site)],
    }),
  )
}

// The web app's own session calls. POST only, so session IDs stay out of
// URLs and access logs.
export function sessionClient() {
  const auth: Interceptor = (next) => async (req) => {
    req.header.set("Authorization", `Bearer ${await mintWebToken()}`)
    return next(req)
  }
  return createClient(
    SessionService,
    createConnectTransport({
      baseUrl: env.privateApiUrl(),
      httpVersion: "1.1",
      defaultTimeoutMs: TIMEOUT_MS,
      interceptors: [auth],
    }),
  )
}

// Admin API calls made with the viewer's session. The API checks their role.
function viewerTransport(viewer: Viewer) {
  const auth: Interceptor = (next) => async (req) => {
    req.header.set("Authorization", `Bearer ${await mintInternalToken(viewer.sid)}`)
    return next(req)
  }
  return createConnectTransport({
    baseUrl: env.privateApiUrl(),
    httpVersion: "1.1",
    defaultTimeoutMs: TIMEOUT_MS,
    interceptors: [auth],
  })
}

export const adminClient = (viewer: Viewer) => createClient(AdminService, viewerTransport(viewer))

export const incidentClient = (viewer: Viewer) => createClient(IncidentService, viewerTransport(viewer))

export const subscriberClient = (viewer: Viewer) => createClient(SubscriberService, viewerTransport(viewer))

export const secretClient = (viewer: Viewer) => createClient(SecretService, viewerTransport(viewer))

export const gitOpsClient = (viewer: Viewer) => createClient(GitOpsService, viewerTransport(viewer))

export const userClient = (viewer: Viewer) => createClient(UserService, viewerTransport(viewer))

export const auditClient = (viewer: Viewer) => createClient(AuditService, viewerTransport(viewer))
