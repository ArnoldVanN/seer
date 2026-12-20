"use server"

import { Code, ConnectError } from "@connectrpc/connect"
import { redirect } from "next/navigation"
import { adminClient } from "@/lib/api"
import { refOf } from "@/lib/refs"
import {
  afterEditHref,
  configBase,
  currentEditor,
  editorError,
  invalidateAfterEdit,
  NO_EDIT_ACCESS,
} from "@/lib/editor"
import { type EndpointFields, endpointSchema, FieldError, fieldsToEndpoint } from "@/lib/endpoint-form"

export type SaveState = {
  error?: string
  fieldErrors?: Partial<Record<keyof EndpointFields, string>>
}

// Puts the endpoint. A new endpoint never replaces an existing endpoint with
// the same key.
// An inline save, from a create dialog in another form, neither revalidates
// nor redirects: revalidating re-renders the page and remounts that form,
// discarding its unsaved changes.
export async function saveEndpoint(
  fields: EndpointFields,
  opts: { create: boolean; inline?: boolean; propose?: boolean },
): Promise<SaveState> {
  const parsed = endpointSchema.safeParse(fields)
  if (!parsed.success) return { error: parsed.error.issues.map((i) => `${i.path.join(".")}: ${i.message}`).join("\n") }
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  let proposedIn
  try {
    proposedIn = (
      await adminClient(viewer).putEndpoint({
        endpoint: fieldsToEndpoint(parsed.data),
        createOnly: opts.create,
        propose: opts.propose,
      })
    ).proposedIn
  } catch (err) {
    if (err instanceof ConnectError && err.code === Code.AlreadyExists) {
      return { fieldErrors: { key: "Another endpoint already has this key" } }
    }
    return { error: err instanceof FieldError ? err.message : editorError(err) }
  }
  if (opts.inline) return {}
  invalidateAfterEdit()
  redirect(afterEditHref(configBase(), "saved", refOf(parsed.data.site, parsed.data.key), proposedIn))
}

export type DeleteState = { error?: string }

// Without purge the endpoint is disabled and keeps its history, and saving
// it again restores it.
export async function deleteEndpoint(_: DeleteState, form: FormData): Promise<DeleteState> {
  const site = String(form.get("site") ?? "")
  const key = String(form.get("key"))
  const purge = form.get("purge") === "on"
  const propose = form.get("propose") === "true"
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  let proposedIn
  try {
    proposedIn = (await adminClient(viewer).deleteEndpoint({ site, key, purge, propose })).proposedIn
  } catch (err) {
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  redirect(afterEditHref(configBase(), purge ? "deleted" : "disabled", refOf(site, key), proposedIn))
}
