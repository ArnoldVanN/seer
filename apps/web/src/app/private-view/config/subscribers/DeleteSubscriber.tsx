"use client"

import { useActionState } from "react"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { deleteSubscriber, type DeleteState } from "./actions"

export function DeleteSubscriber({ id, email }: { id: string; email: string }) {
  const [state, action, pending] = useActionState<DeleteState, FormData>(deleteSubscriber, {})
  const button = (
    <Button type="submit" variant="outline" size="sm" disabled={pending} aria-label={`Remove ${email}`}>
      {pending ? "Removing…" : "Remove"}
    </Button>
  )
  return (
    <form action={action}>
      <input type="hidden" name="id" value={id} />
      {state.error ? (
        <Tooltip>
          <TooltipTrigger asChild>{button}</TooltipTrigger>
          <TooltipContent>{state.error}</TooltipContent>
        </Tooltip>
      ) : (
        button
      )}
    </form>
  )
}
