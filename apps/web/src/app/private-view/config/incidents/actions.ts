"use server"

import { Code, ConnectError } from "@connectrpc/connect"
import { redirect } from "next/navigation"
import { incidentClient } from "@/lib/api"
import {
  configBase,
  currentEditor,
  editIncidentHref,
  editorError,
  incidentsHref,
  invalidateAfterEdit,
  NO_EDIT_ACCESS,
} from "@/lib/editor"
import {
  type DetailsFields,
  detailsSchema,
  instant,
  kindToProto,
  type NewIncidentFields,
  newIncidentSchema,
  statusToProto,
  type UpdateFields,
  updateSchema,
} from "@/lib/incident-form"

export type ActionState<F> = {
  error?: string
  fieldErrors?: Partial<Record<keyof F, string>>
  // Set once saved, so the form can clear itself.
  saved?: boolean
}

function invalid(issues: { path: PropertyKey[]; message: string }[]) {
  return { error: issues.map((i) => `${i.path.join(".")}: ${i.message}`).join("\n") }
}

// The API names the field of a validation error first, as in "title: ...".
// Errors on the endpoint keys are shown on the endpoints field.
function apiError<F>(err: unknown, fields: (keyof F & string)[]): ActionState<F> {
  if (err instanceof ConnectError && err.code === Code.InvalidArgument) {
    const msg = err.rawMessage
    if (msg.startsWith("endpoint_keys: ") && (fields as string[]).includes("endpoints")) {
      return { fieldErrors: { endpoints: msg.slice("endpoint_keys: ".length) } as ActionState<F>["fieldErrors"] }
    }
  }
  return { error: editorError(err) }
}

export async function createIncident(fields: NewIncidentFields): Promise<ActionState<NewIncidentFields>> {
  const parsed = newIncidentSchema.safeParse(fields)
  if (!parsed.success) return invalid(parsed.error.issues)
  const f = parsed.data
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  let id
  try {
    const { incident } = await incidentClient(viewer).createIncident({
      site: f.site,
      kind: kindToProto(f.kind),
      title: f.title,
      endpointKeys: f.endpoints,
      status: statusToProto(f.kind === "incident" ? f.status : "none"),
      message: f.message,
      startedAt: instant(f.start, f.timezone),
      endsAt: f.kind === "announcement" ? instant(f.end, f.timezone) : undefined,
      silent: !f.notify,
    })
    id = String(incident!.id)
  } catch (err) {
    return apiError(err, ["endpoints"])
  }
  invalidateAfterEdit()
  redirect(editIncidentHref(configBase(), id))
}

export async function editIncident(id: string, fields: DetailsFields): Promise<ActionState<DetailsFields>> {
  const parsed = detailsSchema.safeParse(fields)
  if (!parsed.success) return invalid(parsed.error.issues)
  const f = parsed.data
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await incidentClient(viewer).editIncident({
      id: BigInt(id),
      title: f.title,
      endpointKeys: f.endpoints,
      startedAt: instant(f.start, f.timezone),
      endsAt: f.kind === "announcement" ? instant(f.end, f.timezone) : undefined,
    })
  } catch (err) {
    return apiError(err, ["endpoints"])
  }
  invalidateAfterEdit()
  return { saved: true }
}

export async function postUpdate(incidentId: string, fields: UpdateFields): Promise<ActionState<UpdateFields>> {
  const parsed = updateSchema.safeParse(fields)
  if (!parsed.success) return invalid(parsed.error.issues)
  const f = parsed.data
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await incidentClient(viewer).postStatusUpdate({
      incidentId: BigInt(incidentId),
      status: statusToProto(f.status),
      message: f.message,
      postedAt: instant(f.postedAt, f.timezone),
      silent: !f.notify,
    })
  } catch (err) {
    return apiError(err, [])
  }
  invalidateAfterEdit()
  return { saved: true }
}

export async function editUpdate(id: string, fields: UpdateFields): Promise<ActionState<UpdateFields>> {
  const parsed = updateSchema.safeParse(fields)
  if (!parsed.success) return invalid(parsed.error.issues)
  const f = parsed.data
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await incidentClient(viewer).editStatusUpdate({
      id: BigInt(id),
      status: statusToProto(f.status),
      message: f.message,
      postedAt: instant(f.postedAt, f.timezone),
    })
  } catch (err) {
    return apiError(err, [])
  }
  invalidateAfterEdit()
  return { saved: true }
}

export async function deleteUpdate(id: string): Promise<{ error?: string }> {
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await incidentClient(viewer).deleteStatusUpdate({ id: BigInt(id) })
  } catch (err) {
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  return {}
}

export type DeleteState = { error?: string }

export async function deleteIncident(_: DeleteState, form: FormData): Promise<DeleteState> {
  const id = String(form.get("id"))
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await incidentClient(viewer).deleteIncident({ id: BigInt(id) })
  } catch (err) {
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  redirect(`${incidentsHref(configBase())}?deleted=${encodeURIComponent(form.get("title")?.toString() ?? id)}`)
}
