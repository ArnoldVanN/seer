"use server"

import { Code, ConnectError } from "@connectrpc/connect"
import { redirect } from "next/navigation"
import { adminClient } from "@/lib/api"
import { canonicalRefs, refOf, refSet } from "@/lib/refs"
import {
  afterEditHref,
  configBase,
  currentEditor,
  editorError,
  invalidateAfterEdit,
  maintenanceHref,
  NO_EDIT_ACCESS,
} from "@/lib/editor"
import { FieldError } from "@/lib/form-fields"
import { fieldsToMaintenance, type MaintenanceFields, maintenanceSchema } from "@/lib/maintenance-form"

export type SaveState = {
  error?: string
  fieldErrors?: Partial<Record<keyof MaintenanceFields, string>>
}

// Puts the window. A new window never replaces an existing window with the
// same key.
export async function saveWindow(
  fields: MaintenanceFields,
  opts: { create: boolean; propose?: boolean },
): Promise<SaveState> {
  const parsed = maintenanceSchema.safeParse(fields)
  if (!parsed.success) return { error: parsed.error.issues.map((i) => `${i.path.join(".")}: ${i.message}`).join("\n") }
  let window
  try {
    window = fieldsToMaintenance(parsed.data)
  } catch (err) {
    if (err instanceof FieldError) return { error: err.message }
    throw err
  }
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  const api = adminClient(viewer)
  let proposedIn
  try {
    // The API accepts any endpoint key, so an endpoint deleted since the
    // form loaded would leave the window covering nothing. A proposed
    // window may cover endpoints that are only in the pull request.
    if (!opts.propose) {
      const { endpoints } = await api.listEndpoints({})
      const known = refSet(endpoints)
      const unknown = canonicalRefs(window.site, window.endpointKeys, known).filter((k) => !known.has(k))
      if (unknown.length) return { fieldErrors: { endpoints: `No endpoint with key ${unknown.join(", ")}` } }
    }
    proposedIn = (await api.putMaintenanceWindow({ window, createOnly: opts.create, propose: opts.propose })).proposedIn
  } catch (err) {
    if (err instanceof ConnectError && err.code === Code.AlreadyExists) {
      return { fieldErrors: { key: "Another maintenance window already has this key" } }
    }
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  redirect(afterEditHref(maintenanceHref(configBase()), "saved", refOf(window.site, window.key), proposedIn))
}

export type DeleteState = { error?: string }

export async function deleteWindow(_: DeleteState, form: FormData): Promise<DeleteState> {
  const site = String(form.get("site") ?? "")
  const key = String(form.get("key"))
  const propose = form.get("propose") === "true"
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  let proposedIn
  try {
    proposedIn = (await adminClient(viewer).deleteMaintenanceWindow({ site, key, propose })).proposedIn
  } catch (err) {
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  redirect(afterEditHref(maintenanceHref(configBase()), "deleted", refOf(site, key), proposedIn))
}
