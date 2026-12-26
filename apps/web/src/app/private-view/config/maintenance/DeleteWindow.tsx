"use client"

import { useActionState } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { deleteWindow, type DeleteState } from "./actions"

export function DeleteWindow({
  site,
  windowKey,
  propose = false,
}: {
  site: string
  windowKey: string
  propose?: boolean
}) {
  const [state, action, pending] = useActionState<DeleteState, FormData>(deleteWindow, {})
  return (
    <form action={action} className="argus-config-delete grid gap-3 rounded-lg border border-destructive/30 p-4">
      <h2 className="text-lg font-semibold">Delete</h2>
      <input type="hidden" name="site" value={site} />
      <input type="hidden" name="key" value={windowKey} />
      {propose && <input type="hidden" name="propose" value="true" />}
      <p className="text-sm text-muted-foreground">
        Deleting ends the window at once, so its endpoints count toward uptime and alert again.
      </p>
      {propose && (
        <p className="text-sm text-muted-foreground">
          The deletion is proposed in the pull request and applies once it&apos;s merged.
        </p>
      )}
      {state.error && (
        <Alert variant="destructive">
          <AlertDescription>{state.error}</AlertDescription>
        </Alert>
      )}
      <div>
        <Button type="submit" variant="destructive" disabled={pending}>
          {pending ? (propose ? "Proposing…" : "Deleting…") : propose ? "Propose deletion" : "Delete window"}
        </Button>
      </div>
    </form>
  )
}
