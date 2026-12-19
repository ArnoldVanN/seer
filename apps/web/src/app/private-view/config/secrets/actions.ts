"use server"

import { Code, ConnectError } from "@connectrpc/connect"
import { secretClient } from "@/lib/api"
import { currentEditor, editorError, invalidateAfterEdit, NO_EDIT_ACCESS } from "@/lib/editor"
import { type SecretFields, secretSchema } from "@/lib/secret-form"

export type SaveState = {
  error?: string
  fieldErrors?: Partial<Record<keyof SecretFields, string>>
}

// Creates a secret, or replaces the value of an existing one when create
// is false.
export async function saveSecret(fields: SecretFields, opts: { create: boolean }): Promise<SaveState> {
  const parsed = secretSchema.safeParse(fields)
  if (!parsed.success) return { error: parsed.error.issues.map((i) => `${i.path.join(".")}: ${i.message}`).join("\n") }
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await secretClient(viewer).putSecret({ ...parsed.data, createOnly: opts.create })
  } catch (err) {
    if (err instanceof ConnectError && err.code === Code.AlreadyExists) {
      return { fieldErrors: { name: "Another secret in this scope already has this name" } }
    }
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  return {}
}

export async function deleteSecret(site: string, name: string): Promise<{ error?: string }> {
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await secretClient(viewer).deleteSecret({ site, name })
  } catch (err) {
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  return {}
}
