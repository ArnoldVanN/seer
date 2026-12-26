"use client"

import { useActionState } from "react"
import { CheckRow } from "@/components/config-form"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { deleteEndpoint, type DeleteState } from "./actions"

export function DeleteEndpoint({
  site,
  endpointKey,
  propose = false,
}: {
  site: string
  endpointKey: string
  propose?: boolean
}) {
  const [state, action, pending] = useActionState<DeleteState, FormData>(deleteEndpoint, {})
  return (
    <form action={action} className="argus-config-delete grid gap-3 rounded-lg border border-destructive/30 p-4">
      <h2 className="text-lg font-semibold">Delete</h2>
      <input type="hidden" name="site" value={site} />
      <input type="hidden" name="key" value={endpointKey} />
      {propose && <input type="hidden" name="propose" value="true" />}
      <p className="text-sm text-muted-foreground">
        {propose
          ? "Deleting proposes removing the endpoint in the pull request. Once it's merged, argus disables the endpoint and keeps its history."
          : "Deleting disables the endpoint and keeps its history. Saving it again restores it. Purging deletes the history too."}
      </p>
      {!propose && <CheckRow name="purge" label="Purge its history" />}
      {state.error && (
        <Alert variant="destructive">
          <AlertDescription>{state.error}</AlertDescription>
        </Alert>
      )}
      <div>
        <Button type="submit" variant="destructive" disabled={pending}>
          {pending ? (propose ? "Proposing…" : "Deleting…") : propose ? "Propose deletion" : "Delete endpoint"}
        </Button>
      </div>
    </form>
  )
}
