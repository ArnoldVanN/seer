"use client"

import { useActionState } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { deleteTarget, type DeleteState } from "./actions"

export function DeleteTarget({ targetKey }: { targetKey: string }) {
  const [state, action, pending] = useActionState<DeleteState, FormData>(deleteTarget, {})
  return (
    <form action={action} className="seer-config-delete grid gap-3 rounded-lg border border-destructive/30 p-4">
      <h2 className="text-lg font-semibold">Delete</h2>
      <input type="hidden" name="key" value={targetKey} />
      <p className="text-sm text-muted-foreground">
        Deleting drops the alerts of endpoints that name this target, including alerts already queued. Change their
        alerts first to send them elsewhere.
      </p>
      {state.error && (
        <Alert variant="destructive">
          <AlertDescription>{state.error}</AlertDescription>
        </Alert>
      )}
      <div>
        <Button type="submit" variant="destructive" disabled={pending}>
          {pending ? "Deleting…" : "Delete target"}
        </Button>
      </div>
    </form>
  )
}
