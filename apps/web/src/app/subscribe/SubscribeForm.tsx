"use client"

import { useActionState } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { subscribe, type SubscribeState } from "./actions"

export function SubscribeForm() {
  const [state, action, pending] = useActionState<SubscribeState, FormData>(subscribe, {})
  if (state.sent) {
    return (
      <Alert className="argus-subscribe-sent">
        <AlertDescription>
          Check the inbox of {state.email} for a link that confirms the subscription. Updates are sent once it&apos;s
          confirmed.
        </AlertDescription>
      </Alert>
    )
  }
  return (
    <form action={action} className="argus-form grid gap-4">
      <div className="grid gap-2">
        <Label htmlFor="email">Email address</Label>
        <Input
          id="email"
          name="email"
          type="email"
          autoComplete="email"
          placeholder="name@example.com"
          defaultValue={state.email}
          required
        />
      </div>
      {state.error && (
        <Alert variant="destructive">
          <AlertDescription>{state.error}</AlertDescription>
        </Alert>
      )}
      <Button type="submit" className="argus-button w-full" disabled={pending}>
        {pending ? "Subscribing…" : "Subscribe"}
      </Button>
    </form>
  )
}
