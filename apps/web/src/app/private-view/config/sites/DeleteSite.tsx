"use client"

import { useActionState } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { deleteSite, type DeleteState } from "./actions"

export function DeleteSite({ siteKey }: { siteKey: string }) {
  const [state, action, pending] = useActionState<DeleteState, FormData>(deleteSite, {})
  return (
    <form action={action} className="seer-config-delete grid gap-3 rounded-lg border border-destructive/30 p-4">
      <h2 className="text-lg font-semibold">Delete</h2>
      <input type="hidden" name="key" value={siteKey} />
      <p className="text-sm text-muted-foreground">
        Deleting removes the site. Its hostnames are then served by the config file&apos;s first site. Its dashboards
        and endpoints are kept.
      </p>
      {state.error && (
        <Alert variant="destructive">
          <AlertDescription>{state.error}</AlertDescription>
        </Alert>
      )}
      <div>
        <Button type="submit" variant="destructive" disabled={pending}>
          {pending ? "Deleting…" : "Delete site"}
        </Button>
      </div>
    </form>
  )
}
