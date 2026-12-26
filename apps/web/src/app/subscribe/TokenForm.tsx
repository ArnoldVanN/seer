"use client"

import { useActionState } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { confirmSubscription, type TokenState, unsubscribe } from "./actions"

const KINDS = {
  confirm: {
    action: confirmSubscription,
    label: "Confirm subscription",
    pending: "Confirming…",
    done: (s: TokenState) => `${s.email} is subscribed. Each email has a link that unsubscribes it.`,
  },
  unsubscribe: {
    action: unsubscribe,
    label: "Unsubscribe",
    pending: "Unsubscribing…",
    done: () => "You're unsubscribed and won't get any more emails.",
  },
}

// A button that sends the token from an email's link. Opening the link
// alone changes nothing, since mail scanners open links too.
export function TokenForm({ kind, token }: { kind: keyof typeof KINDS; token: string }) {
  const k = KINDS[kind]
  const [state, action, pending] = useActionState<TokenState, FormData>(k.action, {})
  if (state.done) {
    return (
      <Alert>
        <AlertDescription>{k.done(state)}</AlertDescription>
      </Alert>
    )
  }
  return (
    <form action={action} className="grid gap-4">
      <input type="hidden" name="token" value={token} />
      {state.error && (
        <Alert variant="destructive">
          <AlertDescription>{state.error}</AlertDescription>
        </Alert>
      )}
      <Button type="submit" className="argus-button w-full" disabled={pending}>
        {pending ? k.pending : k.label}
      </Button>
    </form>
  )
}
