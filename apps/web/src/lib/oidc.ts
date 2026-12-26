import "server-only"
import * as client from "openid-client"
import { env } from "./env"

let configPromise: Promise<client.Configuration> | null = null

// Discovery runs once per process; a failure is retried on the next login.
export function oidcConfig(): Promise<client.Configuration> {
  const o = env.oidc()
  if (!o) throw new Error("OIDC is not configured")
  if (!configPromise) {
    configPromise = client.discovery(new URL(o.issuer), o.clientId, o.clientSecret).catch((err) => {
      configPromise = null
      throw err
    })
  }
  return configPromise
}

export const OIDC_FLOW_COOKIE = "argus_oidc"

// The sign-in allowlist: a user gets in with any allowed group, or a verified
// email on an allowed domain (for providers like Google that send no groups).
// With neither list set, everyone the provider authenticates gets in.
export function oidcAllowed(
  o: { allowedGroups: string[]; allowedDomains: string[] },
  groups: string[],
  claims: Record<string, unknown>,
): boolean {
  if (o.allowedGroups.length === 0 && o.allowedDomains.length === 0) return true
  if (groups.some((g) => o.allowedGroups.includes(g))) return true
  // Unverified emails are ignored: some providers let users set any address.
  if (claims.email_verified !== true || typeof claims.email !== "string") return false
  const domain = claims.email.split("@").pop()?.toLowerCase()
  return !!domain && o.allowedDomains.includes(domain)
}

// The value of ARGUS_OIDC_GROUPS_CLAIM in claims. A name that isn't a claim
// itself is read as a dotted path, such as Keycloak's realm_access.roles.
// Keys may contain dots themselves, like Zitadel's
// urn:zitadel:iam:org:project:roles or a Keycloak client ID such as
// status.acme.com, so each level tries the longest matching key first.
export function groupsClaimValue(claims: Record<string, unknown>, name: string): unknown {
  return lookup(claims, name.split("."))
}

function lookup(v: unknown, parts: string[]): unknown {
  if (parts.length === 0) return v
  if (typeof v !== "object" || v === null) return undefined
  for (let n = parts.length; n > 0; n--) {
    const key = parts.slice(0, n).join(".")
    if (!(key in v)) continue
    const found = lookup((v as Record<string, unknown>)[key], parts.slice(n))
    if (found !== undefined) return found
  }
  return undefined
}

// Groups from a groups claim's value: a list, one string, or an object whose
// keys are the groups, as Zitadel sends its roles.
export function groupsFrom(value: unknown): string[] {
  if (Array.isArray(value)) return value.map(String)
  if (typeof value === "string") return [value]
  if (typeof value === "object" && value !== null) return Object.keys(value)
  return []
}
