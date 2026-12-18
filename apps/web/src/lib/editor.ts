import "server-only"
import { Code, ConnectError } from "@connectrpc/connect"
import { revalidatePath } from "next/cache"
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

export const sitesHref = (base: string) => `${base}/sites`

export const siteHref = (base: string, key: string) => `${sitesHref(base)}/${encodeURIComponent(key)}`

export const newSiteHref = (base: string) => `${sitesHref(base)}/${NEW}`

export const templatesHref = (base: string) => `${base}/templates`

export const templateHref = (base: string, key: string) => `${templatesHref(base)}/${encodeURIComponent(key)}`

export const newTemplateHref = (base: string) => `${templatesHref(base)}/${NEW}`

export const maintenanceHref = (base: string) => `${base}/maintenance`

export const windowHref = (base: string, key: string) => `${maintenanceHref(base)}/${encodeURIComponent(key)}`

export const newWindowHref = (base: string) => `${maintenanceHref(base)}/${NEW}`

export const targetsHref = (base: string) => `${base}/targets`

export const targetHref = (base: string, key: string) => `${targetsHref(base)}/${encodeURIComponent(key)}`

export const newTargetHref = (base: string) => `${targetsHref(base)}/${NEW}`

// The editor's sections, in the order the header menu and the config tabs
// list them.
export const CONFIG_SECTIONS = [
  { id: "endpoints", label: "Endpoints", href: (base: string) => base },
  { id: "dashboards", label: "Dashboards", href: dashboardsHref },
  { id: "sites", label: "Sites", href: sitesHref },
  { id: "templates", label: "Check templates", href: templatesHref },
  { id: "maintenance", label: "Maintenance", href: maintenanceHref },
  { id: "targets", label: "Alert targets", href: targetsHref },
] as const

export type ConfigSection = (typeof CONFIG_SECTIONS)[number]["id"]

// Called by the editor's actions before redirecting after a save or delete.
// Links in the editor's tables prefetch the edit pages, and without this the
// client reuses a page prefetched before the save, showing the old values.
// It also drops this replica's cached public data, so its status pages show
// the change sooner.
export const invalidateAfterEdit = () => revalidatePath("/", "layout")

// A key for an editor form, new on every server render. Next keeps
// recently visited routes mounted in a hidden <Activity> and restores them
// with their state, so without it a form shows what it held on the last
// visit instead of what this render loaded: the old values after a save, or
// the last created item on a create page.
export const freshFormKey = () => crypto.randomUUID()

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

// Resolves to undefined when the item was deleted after the list it came
// from was fetched.
export function unlessDeleted<T>(p: Promise<T>): Promise<T | undefined> {
  return p.catch((err) => {
    if (err instanceof ConnectError && err.code === Code.NotFound) return undefined
    throw err
  })
}
