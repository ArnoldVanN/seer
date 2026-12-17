import "server-only"
import { currentSite, listPrivateDashboards } from "./data"
import { getViewer, type Viewer } from "./session"

// Signed-in viewers switch between two views of a site's dashboards: the
// public view at / shows what visitors see, the private view under the
// private path prefix shows the private dashboards their groups allow. Public
// dashboards belong to the public view only, except on a private site, where
// there's no public view and the private view shows every dashboard.

export type View = "public" | "private"

export async function privateView(viewer: Viewer) {
  const [site, all] = await Promise.all([currentSite(), listPrivateDashboards(viewer)])
  const dashboards = site.private ? all : all.filter((d) => d.visibility === "private")
  return { dashboards, canSwitch: !site.private }
}

// The view switch for the public view: null for visitors and for viewers
// with no private dashboards. A failing private API omits the switch rather
// than the public page.
export async function publicViewSwitch(): Promise<View | null> {
  const viewer = await getViewer().catch(() => null)
  if (!viewer || !(await currentSite()).hasPrivate) return null
  try {
    const { dashboards } = await privateView(viewer)
    return dashboards.length > 0 ? "public" : null
  } catch (err) {
    console.error("private dashboards for the view switch:", err)
    return null
  }
}
