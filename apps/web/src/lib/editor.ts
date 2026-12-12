import "server-only"
import { Code, ConnectError } from "@connectrpc/connect"
import { privateBase } from "./routing"
import { getViewer, requireViewer, type Viewer } from "./session"

export const configBase = () => `${privateBase()}/config`

// An endpoint's edit page, or "new" for the create page.
export const endpointHref = (base: string, key: string) => `${base}/endpoints/${encodeURIComponent(key)}`

export const NO_EDIT_ACCESS = "You can't edit config. Sign in again as admin."

// For config editor pages: the viewer, or null when they may not edit.
// Signed-out viewers are redirected to the login page.
export async function requireEditor(next: string): Promise<Viewer | null> {
  const viewer = await requireViewer(next)
  return viewer.canEditConfig ? viewer : null
}

// For config editor actions: the viewer, or null when they may not edit.
export async function currentEditor(): Promise<Viewer | null> {
  const viewer = await getViewer()
  return viewer?.canEditConfig ? viewer : null
}

// What to tell an editor about a failed admin API call. Validation errors
// come one per line.
export function editorError(err: unknown): string {
  if (err instanceof ConnectError) {
    switch (err.code) {
      case Code.InvalidArgument:
      case Code.FailedPrecondition:
      case Code.AlreadyExists:
      case Code.NotFound:
        return err.rawMessage
      case Code.PermissionDenied:
      case Code.Unauthenticated:
        return NO_EDIT_ACCESS
    }
  }
  console.error("config editor:", err)
  return "Seer's API couldn't save the change. Try again."
}
