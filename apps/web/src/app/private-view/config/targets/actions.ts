"use server"

import { Code, ConnectError } from "@connectrpc/connect"
import { redirect } from "next/navigation"
import { adminClient } from "@/lib/api"
import { configBase, currentEditor, editorError, invalidateAfterEdit, NO_EDIT_ACCESS, targetsHref } from "@/lib/editor"
import { FieldError } from "@/lib/form-fields"
import { fieldsToTarget, type TargetFields, targetSchema } from "@/lib/target-form"

export type SaveState = {
  error?: string
  fieldErrors?: Partial<Record<keyof TargetFields, string>>
}

// Puts the target. A new target never replaces an existing target with the
// same key.
export async function saveTarget(fields: TargetFields, opts: { create: boolean }): Promise<SaveState> {
  const parsed = targetSchema.safeParse(fields)
  if (!parsed.success) return { error: parsed.error.issues.map((i) => `${i.path.join(".")}: ${i.message}`).join("\n") }
  let target
  try {
    target = fieldsToTarget(parsed.data)
  } catch (err) {
    if (err instanceof FieldError) return { error: err.message }
    throw err
  }
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await adminClient(viewer).putAlertTarget({ target, createOnly: opts.create })
  } catch (err) {
    if (err instanceof ConnectError && err.code === Code.AlreadyExists) {
      return { fieldErrors: { key: "Another alert target already has this key" } }
    }
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  redirect(`${targetsHref(configBase())}?saved=${encodeURIComponent(target.key)}`)
}

export type DeleteState = { error?: string }

export async function deleteTarget(_: DeleteState, form: FormData): Promise<DeleteState> {
  const key = String(form.get("key"))
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await adminClient(viewer).deleteAlertTarget({ key })
  } catch (err) {
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  redirect(`${targetsHref(configBase())}?deleted=${encodeURIComponent(key)}`)
}
