"use server"

import { Code, ConnectError } from "@connectrpc/connect"
import { redirect } from "next/navigation"
import { adminClient } from "@/lib/api"
import { configBase, currentEditor, editorError, invalidateAfterEdit, maintenanceHref, NO_EDIT_ACCESS } from "@/lib/editor"
import { FieldError } from "@/lib/form-fields"
import { fieldsToMaintenance, type MaintenanceFields, maintenanceSchema } from "@/lib/maintenance-form"

export type SaveState = {
  error?: string
  fieldErrors?: Partial<Record<keyof MaintenanceFields, string>>
}

// Puts the window. A new window never replaces an existing window with the
// same key.
export async function saveWindow(fields: MaintenanceFields, opts: { create: boolean }): Promise<SaveState> {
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
  try {
    // The API accepts any endpoint key, so an endpoint deleted since the
    // form loaded would leave the window covering nothing.
    const { endpoints } = await api.listEndpoints({})
    const known = new Set(endpoints.map((e) => e.key))
    const unknown = window.endpointKeys.filter((k) => !known.has(k))
    if (unknown.length) return { fieldErrors: { endpoints: `No endpoint with key ${unknown.join(", ")}` } }
    await api.putMaintenanceWindow({ window, createOnly: opts.create })
  } catch (err) {
    if (err instanceof ConnectError && err.code === Code.AlreadyExists) {
      return { fieldErrors: { key: "Another maintenance window already has this key" } }
    }
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  redirect(`${maintenanceHref(configBase())}?saved=${encodeURIComponent(window.key)}`)
}

export type DeleteState = { error?: string }

export async function deleteWindow(_: DeleteState, form: FormData): Promise<DeleteState> {
  const key = String(form.get("key"))
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await adminClient(viewer).deleteMaintenanceWindow({ key })
  } catch (err) {
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  redirect(`${maintenanceHref(configBase())}?deleted=${encodeURIComponent(key)}`)
}
