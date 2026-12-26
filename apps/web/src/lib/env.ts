import "server-only"
import { adminCredentials } from "./admin-credentials"
import { publicApiUrl } from "./api-url"

function list(name: string): string[] {
  return (process.env[name] || "")
    .split(",")
    .map((v) => v.trim())
    .filter(Boolean)
}

function required(name: string): string {
  const v = process.env[name]
  if (!v) throw new Error(`${name} is not set`)
  return v
}

export const env = {
  // In-cluster URLs of the Go API's public and private ports.
  publicApiUrl,
  privateApiUrl: () => process.env.ARGUS_PRIVATE_API_URL || "http://localhost:8081",
  internalJwtSecret: () => required("ARGUS_INTERNAL_JWT_SECRET"),
  sessionSecret: () => required("ARGUS_SESSION_SECRET"),

  oidc: () => {
    const issuer = process.env.ARGUS_OIDC_ISSUER
    if (!issuer) return null
    return {
      issuer,
      clientId: required("ARGUS_OIDC_CLIENT_ID"),
      clientSecret: process.env.ARGUS_OIDC_CLIENT_SECRET,
      scopes: process.env.ARGUS_OIDC_SCOPES || "openid profile email",
      groupsClaim: process.env.ARGUS_OIDC_GROUPS_CLAIM || "groups",
      name: process.env.ARGUS_OIDC_NAME || "SSO",
      // Who may sign in at all. Both empty lets in anyone the provider
      // authenticates.
      allowedGroups: list("ARGUS_OIDC_ALLOWED_GROUPS"),
      allowedDomains: list("ARGUS_OIDC_ALLOWED_DOMAINS").map((d) => d.toLowerCase().replace(/^@/, "")),
    }
  },

  admin: () => {
    const a = adminCredentials()
    if (!a) return null
    const groups = process.env.ARGUS_ADMIN_GROUPS ? list("ARGUS_ADMIN_GROUPS") : ["admin"]
    return { ...a, groups }
  },
}
