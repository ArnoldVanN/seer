import { create } from "@bufbuild/protobuf"
import {
  type AlertTarget,
  AlertTargetSchema,
  ChatTargetSchema,
  EmailTargetSchema,
  WebhookTargetSchema,
} from "@seer/protos/admin"
import type { Option } from "@/components/config-form"
import { z } from "zod"
import { parseHeaders } from "./endpoint-form"
import { keyField, lines, REQUIRED, siteField } from "./form-fields"

export const TARGET_TYPES: Option[] = [
  { value: "webhook", label: "Webhook", description: "Receives each alert as JSON" },
  { value: "slack", label: "Slack", description: "A Slack incoming webhook" },
  { value: "discord", label: "Discord", description: "A Discord incoming webhook" },
  { value: "email", label: "Email", description: "Sent through the server under smtp in the config file" },
]

const HTTP_URL = /^https?:\/\/[^\s/]+\S*$/i
// In git mode the URL is a ${VAR} reference to seer's environment, which the
// API checks once expanded.
const ENV_REF = /\$\{[A-Za-z_][A-Za-z0-9_]*\}/
const EMAIL = /^[^\s@]+@[^\s@]+$/
// RFC 9110 token, which HTTP methods and header names must be.
const TOKEN = /^[!#$%&'*+\-.^_`|~0-9a-z]+$/i

// The config editor's alert target form. url is the webhook URL for every
// type but email, and to holds an email target's addresses, one per line.
// The API omits a stored target's URL and header values, so storedType names
// the type they were stored with, and leaving them empty keeps them.
export const targetSchema = z
  .object({
    key: keyField,
    site: siteField,
    type: z.enum(["webhook", "slack", "discord", "email"]),
    url: z.string(),
    method: z.string(),
    headers: z.string(),
    to: z.string(),
    storedType: z.string(),
  })
  .superRefine((f, ctx) => {
    const issue = (path: string, message: string) => ctx.addIssue({ code: "custom", path: [path], message })
    if (f.type === "email") {
      const to = lines(f.to)
      const bad = to.filter((a) => !EMAIL.test(a))
      if (!to.length) issue("to", REQUIRED)
      else if (bad.length) issue("to", `Not an email address: ${bad.join(", ")}`)
      return
    }
    const kept = f.storedType === f.type
    if (!f.url.trim()) {
      if (!kept) issue("url", REQUIRED)
    } else if (!ENV_REF.test(f.url) && !HTTP_URL.test(f.url.trim())) issue("url", "Use an http:// or https:// URL")
    if (f.type !== "webhook") return
    if (f.method.trim() && !TOKEN.test(f.method.trim())) issue("method", "Use an HTTP method, such as POST or PUT")
    let headers: Record<string, string>
    try {
      headers = parseHeaders(f.headers)
    } catch {
      return issue("headers", "Write each line as Name: value")
    }
    const badName = Object.keys(headers).find((k) => !TOKEN.test(k))
    const noValue = Object.keys(headers).find((k) => !headers[k] && !kept)
    if (badName) issue("headers", `${badName} is not a valid header name`)
    else if (noValue) issue("headers", `${noValue} needs a value`)
  })

export type TargetFields = z.infer<typeof targetSchema>

export const emptyTarget: TargetFields = {
  key: "",
  site: "",
  type: "webhook",
  url: "",
  method: "",
  headers: "",
  to: "",
  storedType: "",
}

// The URL and header values are empty, as the API returns them.
export function targetToFields(t: AlertTarget): TargetFields {
  const f = { ...emptyTarget, key: t.key, site: t.site, storedType: t.kind.case ?? "" }
  switch (t.kind.case) {
    case "webhook":
      return {
        ...f,
        type: "webhook",
        method: t.kind.value.method,
        headers: Object.keys(t.kind.value.headers)
          .map((k) => `${k}:`)
          .join("\n"),
      }
    case "slack":
    case "discord":
      return { ...f, type: t.kind.case }
    case "email":
      return { ...f, type: "email", to: t.kind.value.to.join("\n") }
  }
  return f
}

export function fieldsToTarget(f: TargetFields): AlertTarget {
  const t = create(AlertTargetSchema, { key: f.key.trim(), site: f.site.trim() })
  const url = f.url.trim()
  switch (f.type) {
    case "webhook":
      t.kind = {
        case: "webhook",
        value: create(WebhookTargetSchema, {
          url,
          method: f.method.trim().toUpperCase(),
          headers: parseHeaders(f.headers),
        }),
      }
      break
    case "slack":
    case "discord":
      t.kind = { case: f.type, value: create(ChatTargetSchema, { webhookUrl: url }) }
      break
    case "email":
      t.kind = { case: "email", value: create(EmailTargetSchema, { to: lines(f.to) }) }
      break
  }
  return t
}

// Where the target sends alerts, for the targets table. urlHost is the
// GetAlertTarget response's, which gives only the host of a webhook URL.
export function describeTarget(t: AlertTarget, urlHost: string): string {
  return t.kind.case === "email" ? t.kind.value.to.join(", ") : urlHost
}
