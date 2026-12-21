"use server"

import { Code, ConnectError } from "@connectrpc/connect"
import { headers } from "next/headers"
import { publicClient } from "@/lib/api"
import { requestHost } from "@/lib/data"
import { clientAddress } from "@/lib/origin"

// email is echoed back so the form keeps it, as in the login form.
export type SubscribeState = { error?: string; sent?: boolean; email?: string }

export async function subscribe(_: SubscribeState, form: FormData): Promise<SubscribeState> {
  const email = String(form.get("email") ?? "").trim()
  try {
    await publicClient({ host: await requestHost() }, clientAddress(await headers())).subscribe({ email })
  } catch (err) {
    if (!(err instanceof ConnectError)) throw err
    switch (err.code) {
      case Code.InvalidArgument:
        return { error: "Enter an email address like name@example.com.", email }
      case Code.FailedPrecondition:
        if (atSubscriberLimit(err)) return { error: SUBSCRIBER_LIMIT, email }
        return { error: "This status page doesn't take email subscribers.", email }
      case Code.ResourceExhausted:
        return { error: "Too many subscription requests. Try again later.", email }
    }
    throw err
  }
  return { sent: true, email }
}

const SUBSCRIBER_LIMIT = "This status page has reached its limit of email subscribers."

function atSubscriberLimit(err: ConnectError) {
  return err.code === Code.FailedPrecondition && err.rawMessage.startsWith("subscriber limit")
}

export type TokenState = { done?: boolean; email?: string; error?: string }

export async function confirmSubscription(_: TokenState, form: FormData): Promise<TokenState> {
  try {
    const { email } = await publicClient({ host: await requestHost() }).confirmSubscription({
      token: String(form.get("token") ?? ""),
    })
    return { done: true, email }
  } catch (err) {
    if (err instanceof ConnectError && err.code === Code.NotFound) {
      return { error: "This link has expired. Subscribe again to get a new one." }
    }
    if (err instanceof ConnectError && atSubscriberLimit(err)) return { error: SUBSCRIBER_LIMIT }
    throw err
  }
}

export async function unsubscribe(_: TokenState, form: FormData): Promise<TokenState> {
  await publicClient({ host: await requestHost() }).unsubscribe({ token: String(form.get("token") ?? "") })
  return { done: true }
}
