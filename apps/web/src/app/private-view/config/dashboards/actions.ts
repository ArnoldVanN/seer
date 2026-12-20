"use server"

import { Code, ConnectError } from "@connectrpc/connect"
import { redirect } from "next/navigation"
import type { FieldPath } from "react-hook-form"
import { adminClient } from "@/lib/api"
import { refOf } from "@/lib/refs"
import { type DashboardFields, dashboardSchema, fieldsToDashboard } from "@/lib/dashboard-form"
import {
  afterEditHref,
  configBase,
  currentEditor,
  dashboardsHref,
  editorError,
  invalidateAfterEdit,
  NO_EDIT_ACCESS,
} from "@/lib/editor"

export type SaveState = {
  error?: string
  fieldErrors?: Partial<Record<FieldPath<DashboardFields>, string>>
}

// Puts the dashboard. A new dashboard never replaces an existing dashboard
// with the same key.
// An inline save, from a create dialog in another form, neither revalidates
// nor redirects: revalidating re-renders the page and remounts that form,
// discarding its unsaved changes.
export async function saveDashboard(
  fields: DashboardFields,
  opts: { create: boolean; inline?: boolean; propose?: boolean },
): Promise<SaveState> {
  const parsed = dashboardSchema.safeParse(fields)
  if (!parsed.success) return { error: parsed.error.issues.map((i) => `${i.path.join(".")}: ${i.message}`).join("\n") }
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  const api = adminClient(viewer)
  let proposedIn
  try {
    // An endpoint purged since the form loaded would leave a dead entry.
    // Disabled endpoints count, as in the config file. A proposed change
    // may list endpoints that are only in the pull request, and the API
    // checks it against the pull request.
    if (!opts.propose) {
      const { endpoints } = await api.listEndpoints({})
      const known = new Set(endpoints.map((e) => e.key))
      const fieldErrors: SaveState["fieldErrors"] = {}
      parsed.data.sections.forEach((s, i) => {
        const unknown = s.endpoints.filter((k) => !known.has(k))
        if (unknown.length) fieldErrors[`sections.${i}.endpoints`] = `No endpoint with key ${unknown.join(", ")}`
      })
      if (Object.keys(fieldErrors).length) return { fieldErrors }
    }
    proposedIn = (
      await api.putDashboard({
        dashboard: fieldsToDashboard(parsed.data),
        createOnly: opts.create,
        propose: opts.propose,
      })
    ).proposedIn
  } catch (err) {
    if (err instanceof ConnectError && err.code === Code.AlreadyExists) {
      return { fieldErrors: { key: "Another dashboard already has this key" } }
    }
    return { error: editorError(err) }
  }
  if (opts.inline) return {}
  invalidateAfterEdit()
  redirect(afterEditHref(dashboardsHref(configBase()), "saved", refOf(parsed.data.site, parsed.data.key), proposedIn))
}

export type DeleteState = { error?: string }

export async function deleteDashboard(_: DeleteState, form: FormData): Promise<DeleteState> {
  const site = String(form.get("site") ?? "")
  const key = String(form.get("key"))
  const propose = form.get("propose") === "true"
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  let proposedIn
  try {
    proposedIn = (await adminClient(viewer).deleteDashboard({ site, key, propose })).proposedIn
  } catch (err) {
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  redirect(afterEditHref(dashboardsHref(configBase()), "deleted", refOf(site, key), proposedIn))
}
