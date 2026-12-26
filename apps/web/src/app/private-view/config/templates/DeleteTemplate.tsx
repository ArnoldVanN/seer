"use client"

import { useActionState } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { deleteTemplate, type DeleteState } from "./actions"

export function DeleteTemplate({ templateKey }: { templateKey: string }) {
  const [state, action, pending] = useActionState<DeleteState, FormData>(deleteTemplate, {})
  return (
    <form action={action} className="argus-config-delete grid gap-3 rounded-lg border border-destructive/30 p-4">
      <h2 className="text-lg font-semibold">Delete</h2>
      <input type="hidden" name="key" value={templateKey} />
      <p className="text-sm text-muted-foreground">
        Deleting removes the template from the pickers. Endpoints created from it keep their settings.
      </p>
      {state.error && (
        <Alert variant="destructive">
          <AlertDescription>{state.error}</AlertDescription>
        </Alert>
      )}
      <div>
        <Button type="submit" variant="destructive" disabled={pending}>
          {pending ? "Deleting…" : "Delete template"}
        </Button>
      </div>
    </form>
  )
}
