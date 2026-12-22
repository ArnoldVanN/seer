import "server-only"
import { canManageUsers } from "./roles"
import { privateBase } from "./routing"
import { requireViewerWith, type Viewer, viewerWith } from "./session"

export const usersBase = () => `${privateBase()}/users`

export const auditBase = () => `${privateBase()}/audit`

export const userHref = (base: string, subject: string) => `${base}/${encodeURIComponent(subject)}`

export const NO_ADMIN_ACCESS = "Your account can't manage users. Ask an admin for the admin role."

export const requireAdmin = (next: string): Promise<Viewer | null> => requireViewerWith(next, canManageUsers)

export const currentAdmin = (): Promise<Viewer | null> => viewerWith(canManageUsers)

// How a user signs in, from their subject's prefix.
export const signInMethod = (subject: string) => (subject.startsWith("admin:") ? "Admin login" : "SSO")
