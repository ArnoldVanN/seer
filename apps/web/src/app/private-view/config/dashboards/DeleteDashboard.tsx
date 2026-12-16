"use client"

import { useActionState } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { deleteDashboard, type DeleteState } from "./actions"

export function DeleteDashboard({ dashboardKey }: { dashboardKey: string }) {
  const [state, action, pending] = useActionState<DeleteState, FormData>(deleteDashboard, {})
  return (
    <form action={action} className="seer-config-delete grid gap-3 rounded-lg border border-destructive/30 p-4">
      <h2 className="text-lg font-semibold">Delete</h2>
      <input type="hidden" name="key" value={dashboardKey} />
      <p className="text-sm text-muted-foreground">
        Deleting removes the dashboard and its page. Its endpoints and their history are kept.
      </p>
      {state.error && (
        <Alert variant="destructive">
          <AlertDescription>{state.error}</AlertDescription>
        </Alert>
      )}
      <div>
        <Button type="submit" variant="destructive" disabled={pending}>
          {pending ? "Deleting…" : "Delete dashboard"}
        </Button>
      </div>
    </form>
  )
}
