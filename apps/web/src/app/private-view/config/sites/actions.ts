"use server"

import { Code, ConnectError } from "@connectrpc/connect"
import { redirect } from "next/navigation"
import { adminClient } from "@/lib/api"
import {
  afterEditHref,
  configBase,
  currentEditor,
  editorError,
  invalidateAfterEdit,
  NO_EDIT_ACCESS,
  sitesHref,
} from "@/lib/editor"
import { FieldError } from "@/lib/form-fields"
import { fieldsToSite, type SiteFields, siteSchema } from "@/lib/site-form"

export type SaveState = {
  error?: string
  fieldErrors?: Partial<Record<keyof SiteFields, string>>
}

// Puts the site. A new site never replaces an existing site with the same
// key.
// An inline save, from a create dialog in another form, neither revalidates
// nor redirects: revalidating re-renders the page and remounts that form,
// discarding its unsaved changes.
export async function saveSite(
  fields: SiteFields,
  opts: { create: boolean; inline?: boolean; propose?: boolean },
): Promise<SaveState> {
  const parsed = siteSchema.safeParse(fields)
  if (!parsed.success) return { error: parsed.error.issues.map((i) => `${i.path.join(".")}: ${i.message}`).join("\n") }
  let site
  try {
    site = fieldsToSite(parsed.data)
  } catch (err) {
    if (err instanceof FieldError) return { error: err.message }
    throw err
  }
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  const api = adminClient(viewer)
  let proposedIn
  try {
    // A dashboard deleted since the form loaded would leave a dead entry in
    // the site's list. A proposed change may list dashboards that are only
    // in the pull request, and the API checks it against the pull request.
    if (!opts.propose) {
      const { dashboards } = await api.listDashboards({})
      const known = new Set(dashboards.map((d) => d.key))
      const unknown = site.dashboards.filter((k) => !known.has(k))
      if (unknown.length) return { fieldErrors: { dashboards: `No dashboard with key ${unknown.join(", ")}` } }
    }
    proposedIn = (await api.putSite({ site, createOnly: opts.create, propose: opts.propose })).proposedIn
  } catch (err) {
    if (err instanceof ConnectError && err.code === Code.AlreadyExists) {
      // The API reports a host on another site with the same code as a
      // taken key.
      if (err.rawMessage.startsWith("host ")) return { fieldErrors: { hosts: `Host${err.rawMessage.slice(4)}` } }
      return { fieldErrors: { key: "Another site already has this key" } }
    }
    return { error: editorError(err) }
  }
  if (opts.inline) return {}
  invalidateAfterEdit()
  redirect(afterEditHref(sitesHref(configBase()), "saved", site.key, proposedIn))
}

export type DeleteState = { error?: string }

export async function deleteSite(_: DeleteState, form: FormData): Promise<DeleteState> {
  const key = String(form.get("key"))
  const propose = form.get("propose") === "true"
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  let proposedIn
  try {
    proposedIn = (await adminClient(viewer).deleteSite({ key, propose })).proposedIn
  } catch (err) {
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  redirect(afterEditHref(sitesHref(configBase()), "deleted", key, proposedIn))
}
