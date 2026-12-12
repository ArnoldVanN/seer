"use client"

import { useActionState } from "react"
import { CheckRow } from "@/components/config-form"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { deleteEndpoint, type DeleteState } from "./actions"

export function DeleteEndpoint({ endpointKey }: { endpointKey: string }) {
  const [state, action, pending] = useActionState<DeleteState, FormData>(deleteEndpoint, {})
  return (
    <form action={action} className="seer-config-delete grid gap-3 rounded-lg border border-destructive/30 p-4">
      <h2 className="text-lg font-semibold">Delete</h2>
      <input type="hidden" name="key" value={endpointKey} />
      <p className="text-sm text-muted-foreground">
        Deleting disables the endpoint and keeps its history. Saving it again restores it. Purging deletes the history too.
      </p>
      <CheckRow name="purge" label="Purge its history" />
      {state.error && (
        <Alert variant="destructive">
          <AlertDescription>{state.error}</AlertDescription>
        </Alert>
      )}
      <div>
        <Button type="submit" variant="destructive" disabled={pending}>
          {pending ? "Deleting…" : "Delete endpoint"}
        </Button>
      </div>
    </form>
  )
}
