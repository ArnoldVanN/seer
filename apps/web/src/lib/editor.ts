import "server-only"
import { Code, ConnectError } from "@connectrpc/connect"
import { privateBase } from "./routing"
import { canEditConfig } from "./roles"
import { requireViewerWith, type Viewer, viewerWith } from "./session"

export const configBase = () => `${privateBase()}/config`

// The create pages' segment. Keys start with a letter or digit, so no edit
// page can have this path. The route folders spell it %5Fnew because Next.js
// treats folders starting with _ as private.
const NEW = "_new"

export const endpointHref = (base: string, key: string) => `${base}/endpoints/${encodeURIComponent(key)}`

export const newEndpointHref = (base: string) => `${base}/endpoints/${NEW}`

export const dashboardsHref = (base: string) => `${base}/dashboards`

export const dashboardHref = (base: string, key: string) => `${dashboardsHref(base)}/${encodeURIComponent(key)}`

export const newDashboardHref = (base: string) => `${dashboardsHref(base)}/${NEW}`

// The editor's sections, in the order the header menu and the config tabs
// list them.
export const CONFIG_SECTIONS = [
  { id: "endpoints", label: "Endpoints", href: (base: string) => base },
  { id: "dashboards", label: "Dashboards", href: dashboardsHref },
] as const

export type ConfigSection = (typeof CONFIG_SECTIONS)[number]["id"]

export const NO_EDIT_ACCESS = "Your account can't edit config. Ask an admin for the editor role."

export const requireEditor = (next: string): Promise<Viewer | null> => requireViewerWith(next, canEditConfig)

export const currentEditor = (): Promise<Viewer | null> => viewerWith(canEditConfig)

// What to tell the viewer about a failed admin API call. Validation errors
// come one per line.
export function editorError(err: unknown, noAccess = NO_EDIT_ACCESS): string {
  if (err instanceof ConnectError) {
    switch (err.code) {
      case Code.InvalidArgument:
      case Code.FailedPrecondition:
      case Code.AlreadyExists:
      case Code.NotFound:
        return err.rawMessage
      case Code.PermissionDenied:
      case Code.Unauthenticated:
        return noAccess
    }
  }
  console.error("admin API:", err)
  return "Seer's API couldn't save the change. Try again."
}
