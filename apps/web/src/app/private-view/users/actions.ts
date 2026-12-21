"use server"

import { redirect } from "next/navigation"
import { userClient } from "@/lib/api"
import { editorError } from "@/lib/editor"
import type { Role } from "@/lib/roles"
import { currentAdmin, NO_ADMIN_ACCESS, userHref, usersBase } from "@/lib/user-admin"

export type UserActionState = { error?: string }

// What the user page reports after a change, from its changed parameter.
export type Change = "role" | "blocked" | "unblocked" | "signed-out"

type Client = ReturnType<typeof userClient>

async function change(
  form: FormData,
  done: Change,
  run: (users: Client, subject: string) => Promise<unknown>,
): Promise<UserActionState> {
  const subject = String(form.get("subject"))
  const viewer = await currentAdmin()
  if (!viewer) return { error: NO_ADMIN_ACCESS }
  try {
    await run(userClient(viewer), subject)
  } catch (err) {
    return { error: editorError(err, NO_ADMIN_ACCESS) }
  }
  redirect(`${userHref(usersBase(), subject)}?changed=${done}`)
}

export async function setUserRole(_: UserActionState, form: FormData): Promise<UserActionState> {
  const role = Number(form.get("role")) as Role
  return change(form, "role", (users, subject) => users.setUserRole({ subject, role }))
}

export async function setUserBlocked(_: UserActionState, form: FormData): Promise<UserActionState> {
  const blocked = form.get("blocked") === "true"
  return change(form, blocked ? "blocked" : "unblocked", (users, subject) => users.setUserBlocked({ subject, blocked }))
}

export async function revokeUserSessions(_: UserActionState, form: FormData): Promise<UserActionState> {
  return change(form, "signed-out", (users, subject) => users.revokeUserSessions({ subject }))
}
