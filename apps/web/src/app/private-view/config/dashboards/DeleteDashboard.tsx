"use client"

import { useActionState } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { deleteDashboard, type DeleteState } from "./actions"

export function DeleteDashboard({
  site,
  dashboardKey,
  propose = false,
}: {
  site: string
  dashboardKey: string
  propose?: boolean
}) {
  const [state, action, pending] = useActionState<DeleteState, FormData>(deleteDashboard, {})
  return (
    <form action={action} className="argus-config-delete grid gap-3 rounded-lg border border-destructive/30 p-4">
      <h2 className="text-lg font-semibold">Delete</h2>
      <input type="hidden" name="site" value={site} />
      <input type="hidden" name="key" value={dashboardKey} />
      {propose && <input type="hidden" name="propose" value="true" />}
      <p className="text-sm text-muted-foreground">
        Deleting removes the dashboard and its page. Its endpoints and their history are kept.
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
          {pending ? (propose ? "Proposing…" : "Deleting…") : propose ? "Propose deletion" : "Delete dashboard"}
        </Button>
      </div>
    </form>
  )
}
