"use server"

import { Code, ConnectError } from "@connectrpc/connect"
import { redirect } from "next/navigation"
import { adminClient } from "@/lib/api"
import { type DashboardFields, dashboardSchema, fieldsToDashboard } from "@/lib/dashboard-form"
import { configBase, currentEditor, dashboardsHref, editorError, NO_EDIT_ACCESS } from "@/lib/editor"
import { lines } from "@/lib/form-fields"

export type SaveState = {
  error?: string
  fieldErrors?: Partial<Record<keyof DashboardFields, string>>
}

// Puts the dashboard. A new dashboard never replaces an existing dashboard
// with the same key.
export async function saveDashboard(fields: DashboardFields, opts: { create: boolean }): Promise<SaveState> {
  const parsed = dashboardSchema.safeParse(fields)
  if (!parsed.success) return { error: parsed.error.issues.map((i) => `${i.path.join(".")}: ${i.message}`).join("\n") }
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  const api = adminClient(viewer)
  try {
    // Endpoint keys are typed by hand, so a typo would leave an empty slot
    // on the dashboard.
    const { endpoints } = await api.listEndpoints({})
    const known = new Set(endpoints.map((e) => e.key))
    const unknown = lines(parsed.data.endpointKeys).filter((k) => !known.has(k))
    if (unknown.length) return { fieldErrors: { endpointKeys: `No endpoint with key ${unknown.join(", ")}` } }
    await api.putDashboard({ dashboard: fieldsToDashboard(parsed.data), createOnly: opts.create })
  } catch (err) {
    if (err instanceof ConnectError && err.code === Code.AlreadyExists) {
      return { fieldErrors: { key: "Another dashboard already has this key" } }
    }
    return { error: editorError(err) }
  }
  redirect(`${dashboardsHref(configBase())}?saved=${encodeURIComponent(parsed.data.key)}`)
}

export type DeleteState = { error?: string }

export async function deleteDashboard(_: DeleteState, form: FormData): Promise<DeleteState> {
  const key = String(form.get("key"))
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await adminClient(viewer).deleteDashboard({ key })
  } catch (err) {
    return { error: editorError(err) }
  }
  redirect(`${dashboardsHref(configBase())}?deleted=${encodeURIComponent(key)}`)
}
