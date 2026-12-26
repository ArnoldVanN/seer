"use client"

import { useActionState } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { deleteSite, type DeleteState } from "./actions"

export function DeleteSite({ siteKey, propose = false }: { siteKey: string; propose?: boolean }) {
  const [state, action, pending] = useActionState<DeleteState, FormData>(deleteSite, {})
  return (
    <form action={action} className="argus-config-delete grid gap-3 rounded-lg border border-destructive/30 p-4">
      <h2 className="text-lg font-semibold">Delete</h2>
      <input type="hidden" name="key" value={siteKey} />
      {propose && <input type="hidden" name="propose" value="true" />}
      <p className="text-sm text-muted-foreground">
        Deleting removes the site. Its hostnames are then served by the config file&apos;s first site. Its dashboards
        and endpoints are kept.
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
          {pending ? (propose ? "Proposing…" : "Deleting…") : propose ? "Propose deletion" : "Delete site"}
        </Button>
      </div>
    </form>
  )
}
