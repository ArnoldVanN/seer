"use server"

import { subscriberClient } from "@/lib/api"
import { currentEditor, editorError, invalidateAfterEdit, NO_EDIT_ACCESS } from "@/lib/editor"

export type DeleteState = { error?: string }

export async function deleteSubscriber(_: DeleteState, form: FormData): Promise<DeleteState> {
  const viewer = await currentEditor()
  if (!viewer) return { error: NO_EDIT_ACCESS }
  try {
    await subscriberClient(viewer).deleteSubscriber({ id: BigInt(String(form.get("id"))) })
  } catch (err) {
    return { error: editorError(err) }
  }
  invalidateAfterEdit()
  return {}
}
