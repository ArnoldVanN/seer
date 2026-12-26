"use client"

import { useActionState } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { deleteIncident, type DeleteState } from "./actions"

export function DeleteIncident({ id, title }: { id: string; title: string }) {
  const [state, action, pending] = useActionState<DeleteState, FormData>(deleteIncident, {})
  return (
    <form action={action} className="argus-config-delete grid gap-3 rounded-lg border border-destructive/30 p-4">
      <h2 className="text-lg font-semibold">Delete</h2>
      <input type="hidden" name="id" value={id} />
      <input type="hidden" name="title" value={title} />
      <p className="text-sm text-muted-foreground">
        Deleting removes it and its updates from the status pages and the incident history. Resolve an incident instead
        to keep its history.
      </p>
      {state.error && (
        <Alert variant="destructive">
          <AlertDescription>{state.error}</AlertDescription>
        </Alert>
      )}
      <div>
        <Button type="submit" variant="destructive" disabled={pending}>
          {pending ? "Deleting…" : "Delete"}
        </Button>
      </div>
    </form>
  )
}
