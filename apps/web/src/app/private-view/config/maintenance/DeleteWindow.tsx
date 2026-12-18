"use client"

import { useActionState } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { deleteWindow, type DeleteState } from "./actions"

export function DeleteWindow({ windowKey }: { windowKey: string }) {
  const [state, action, pending] = useActionState<DeleteState, FormData>(deleteWindow, {})
  return (
    <form action={action} className="seer-config-delete grid gap-3 rounded-lg border border-destructive/30 p-4">
      <h2 className="text-lg font-semibold">Delete</h2>
      <input type="hidden" name="key" value={windowKey} />
      <p className="text-sm text-muted-foreground">
        Deleting ends the window at once, so its endpoints count toward uptime and alert again.
      </p>
      {state.error && (
        <Alert variant="destructive">
          <AlertDescription>{state.error}</AlertDescription>
        </Alert>
      )}
      <div>
        <Button type="submit" variant="destructive" disabled={pending}>
          {pending ? "Deleting…" : "Delete window"}
        </Button>
      </div>
    </form>
  )
}
