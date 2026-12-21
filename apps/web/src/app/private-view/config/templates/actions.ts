"use server"

import { Code, ConnectError } from "@connectrpc/connect"
import { redirect } from "next/navigation"
import { adminClient } from "@/lib/api"
import {
  configBase,
  currentEditor,
  editorError,
  invalidateAfterEdit,
  NO_EDIT_ACCESS,
  templatesHref,
} from "@/lib/editor"
import { type EndpointFields, FieldError, templateSchema } from "@/lib/endpoint-form"
import { fieldsToTemplate } from "@/lib/template-form"

export type SaveState = {
  error?: string
  fieldErrors?: Partial<Record<keyof EndpointFields, string>>
}

// Puts the template. A new template never replaces an existing template with
// the same key.
export async function saveTemplate(fields: EndpointFields, opts: { create: boolean }): Promise<SaveState> {
  const parsed = templateSchema.safeParse(fields)
  if (!parsed.success) return { error: parsed.error.issues.map((i) => `${i.path.join(".")}: ${i.message}`).join("\n") }
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await adminClient(viewer).putCheckTemplate({ template: fieldsToTemplate(parsed.data), createOnly: opts.create })
  } catch (err) {
    if (err instanceof ConnectError && err.code === Code.AlreadyExists) {
      return { fieldErrors: { key: "Another template already has this key" } }
    }
    return { error: err instanceof FieldError ? err.message : editorError(err) }
  }
  invalidateAfterEdit()
  redirect(`${templatesHref(configBase())}?saved=${encodeURIComponent(parsed.data.key)}`)
}

export type DeleteState = { error?: string }

export async function deleteTemplate(_: DeleteState, form: FormData): Promise<DeleteState> {
  const key = String(form.get("key"))
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await adminClient(viewer).deleteCheckTemplate({ key })
  } catch (err) {
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  redirect(`${templatesHref(configBase())}?deleted=${encodeURIComponent(key)}`)
}
