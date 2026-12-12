import { create } from "@bufbuild/protobuf"
import { type Duration, DurationSchema } from "@bufbuild/protobuf/wkt"
import {
  AlertSchema,
  ClientOptionsSchema,
  ClientSSHSchema,
  ClientTLSSchema,
  DNSQuerySchema,
  type Endpoint,
  EndpointSchema,
} from "@seer/protos/admin"
import { LinkSchema } from "@seer/protos/common"
import type { Option } from "@/components/config-form"
import { z } from "zod"

const KEY = /^[a-z0-9][a-z0-9_-]*$/
const REQUIRED = "Required"
const KEY_MESSAGE = "Lowercase letters, digits, - and _ only, starting with a letter or digit"

// Checks a field with the same parser fieldsToEndpoint uses, so the client
// and the server agree on what's valid.
const parses = (parse: (s: string) => unknown) => (s: string) => {
  try {
    parse(s)
    return true
  } catch {
    return false
  }
}

const duration = z.string().trim().refine(parses((s) => parseDuration("", s)), "Use a duration like 30s, 1m or 1h30m")
const requiredDuration = z.string().trim().min(1, REQUIRED).pipe(duration)
const count = z.string().trim().refine(parses((s) => parseCount("", s)), "A whole number, at least 1")
const requiredCount = z.string().trim().min(1, REQUIRED).pipe(count)

const alertSchema = z.object({
  // A provider type (webhook, slack, …), or TARGET_PREFIX and an alert
  // target's key.
  to: z.string().min(1, REQUIRED),
  failureThreshold: requiredCount,
  successThreshold: requiredCount,
  sendOnResolved: z.boolean(),
  description: z.string(),
})

// The config editor's endpoint form, as plain strings and booleans so it
// can be passed between the server and the client component. List fields
// are one entry per line. Which fields are required depends on the type, so
// those are checked at the end.
export const endpointSchema = z
  .object({
    key: z.string().trim().min(1, REQUIRED).regex(KEY, KEY_MESSAGE),
    name: z.string().trim().min(1, REQUIRED),
    group: z.string(),
    site: z.string().trim().refine((s) => !s || KEY.test(s), KEY_MESSAGE),
    description: z.string(),
    links: z.string().refine(parses(parseLinks), "Each line needs a name, then the URL"),
    type: z.string(),
    url: z.string(),
    interval: requiredDuration,
    timeout: duration,
    paused: z.boolean(),
    disabled: z.boolean(),
    method: z.string(),
    headers: z.string().refine(parses(parseHeaders), "Write each line as Name: value"),
    body: z.string(),
    insecure: z.boolean(),
    dnsName: z.string(),
    dnsType: z.string(),
    token: z.string(),
    grace: duration,
    conditions: z.string(),
    failureThreshold: requiredCount,
    successThreshold: requiredCount,
    proxy: z.string(),
    dnsResolver: z.string(),
    tlsCertFile: z.string(),
    tlsKeyFile: z.string(),
    tlsCaFile: z.string(),
    sshHostKeys: z.string(),
    alerts: z.array(alertSchema),
  })
  .superRefine((f, ctx) => {
    const required = (path: string) => ctx.addIssue({ code: "custom", path: [path], message: REQUIRED })
    if (f.type === "push") return
    if (!f.url.trim()) required("url")
    if (!f.timeout.trim()) required("timeout")
    if (!lines(f.conditions).length) required("conditions")
    if (f.type === "dns" && !f.dnsName.trim()) required("dnsName")
  })

export type EndpointFields = z.infer<typeof endpointSchema>
export type AlertFields = z.infer<typeof alertSchema>

// A key made from a name: "Payments API" becomes "payments-api".
export function keyFromName(name: string): string {
  return name
    .normalize("NFKD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9_-]+/g, "-")
    .replace(/^[-_]+|-+$/g, "")
}

// The form's type for an endpoint whose type the API infers from the URL.
// The API's own value is "", which a select item can't hold.
export const AUTO_TYPE = "auto"

export const ENDPOINT_TYPES: Option[] = [
  { value: AUTO_TYPE, label: "Automatic", description: "Inferred from the URL's scheme" },
  { value: "http", label: "HTTP", description: "Requests a URL and checks the response" },
  { value: "tcp", label: "TCP", description: "Opens a connection to host:port" },
  { value: "dns", label: "DNS", description: "Queries a nameserver for a record" },
  { value: "icmp", label: "ICMP", description: "Pings a host" },
  { value: "ssh", label: "SSH", description: "Checks that sshd answers, without signing in" },
  { value: "tls", label: "TLS", description: "Handshakes and checks the certificate" },
  { value: "starttls", label: "STARTTLS", description: "Upgrades an SMTP session to TLS" },
  { value: "websocket", label: "WebSocket", description: "Opens a WebSocket, optionally sends a message" },
  { value: "grpc", label: "gRPC", description: "Calls the standard gRPC health service" },
  { value: "push", label: "Push", description: "Your job pings Seer, Seer runs no check" },
]

// Where an alert can go, besides alert targets.
const ALERT_TYPES: Option[] = [
  { value: "webhook", label: "Webhook", description: "alerting.webhook in the config file" },
  { value: "slack", label: "Slack", description: "alerting.slack in the config file" },
  { value: "discord", label: "Discord", description: "alerting.discord in the config file" },
  { value: "email", label: "Email", description: "alerting.email in the config file" },
]

const TARGET_PREFIX = "target:"

export function alertOptions(targets: string[]): Option[] {
  return [
    ...ALERT_TYPES,
    ...targets.map((t) => ({ value: TARGET_PREFIX + t, label: t, description: "Alert target from the admin API" })),
  ]
}

// Server-side defaults, prefilled so the form shows them.
export const ALERT_DEFAULTS = { failureThreshold: "3", successThreshold: "2" }

export const emptyEndpoint: EndpointFields = {
  key: "",
  name: "",
  group: "",
  site: "",
  description: "",
  links: "",
  type: AUTO_TYPE,
  url: "",
  interval: "1m",
  timeout: "10s",
  paused: false,
  disabled: false,
  method: "GET",
  headers: "",
  body: "",
  insecure: false,
  dnsName: "",
  dnsType: "",
  token: "",
  grace: "",
  conditions: "[STATUS] == 200",
  failureThreshold: "1",
  successThreshold: "1",
  proxy: "",
  dnsResolver: "",
  tlsCertFile: "",
  tlsKeyFile: "",
  tlsCaFile: "",
  sshHostKeys: "",
  alerts: [],
}

export function endpointToFields(e: Endpoint): EndpointFields {
  return {
    key: e.key,
    name: e.name,
    group: e.group,
    site: e.site,
    description: e.description,
    links: e.links.map((l) => `${l.name} ${l.url}`).join("\n"),
    type: e.type || AUTO_TYPE,
    url: e.url,
    interval: formatDuration(e.interval),
    timeout: formatDuration(e.timeout),
    paused: e.paused,
    disabled: e.disabled,
    method: e.method,
    headers: Object.entries(e.headers)
      .map(([k, v]) => `${k}: ${v}`)
      .join("\n"),
    body: e.body,
    insecure: e.insecure,
    dnsName: e.dns?.name ?? "",
    dnsType: e.dns?.type ?? "",
    token: e.token,
    grace: formatDuration(e.grace),
    conditions: e.conditions.join("\n"),
    failureThreshold: countText(e.failureThreshold),
    successThreshold: countText(e.successThreshold),
    proxy: e.client?.proxy ?? "",
    dnsResolver: e.client?.dnsResolver ?? "",
    tlsCertFile: e.client?.tls?.certFile ?? "",
    tlsKeyFile: e.client?.tls?.keyFile ?? "",
    tlsCaFile: e.client?.tls?.caFile ?? "",
    sshHostKeys: e.client?.ssh?.hostKeys.join("\n") ?? "",
    alerts: e.alerts.map((a) => ({
      to: a.target ? TARGET_PREFIX + a.target : a.type,
      failureThreshold: countText(a.failureThreshold),
      successThreshold: countText(a.successThreshold),
      sendOnResolved: a.sendOnResolved ?? true,
      description: a.description,
    })),
  }
}

const countText = (n: number) => (n ? String(n) : "")

// Builds the endpoint to put. Throws FieldError on input the API would
// misread. Everything else is left for the API to validate.
export function fieldsToEndpoint(f: EndpointFields): Endpoint {
  const type = f.type === AUTO_TYPE ? "" : f.type
  const push = type === "push"
  const tls = { certFile: f.tlsCertFile.trim(), keyFile: f.tlsKeyFile.trim(), caFile: f.tlsCaFile.trim() }
  const hostKeys = lines(f.sshHostKeys)
  const client = {
    proxy: f.proxy.trim(),
    dnsResolver: f.dnsResolver.trim(),
    tls: tls.certFile || tls.keyFile || tls.caFile ? create(ClientTLSSchema, tls) : undefined,
    ssh: hostKeys.length ? create(ClientSSHSchema, { hostKeys }) : undefined,
  }
  return create(EndpointSchema, {
    key: f.key.trim(),
    name: f.name.trim(),
    group: f.group.trim(),
    site: f.site.trim(),
    description: f.description.trim(),
    links: parseLinks(f.links),
    type,
    url: push ? "" : f.url.trim(),
    interval: parseDuration("Interval", f.interval),
    timeout: push ? undefined : parseDuration("Timeout", f.timeout),
    paused: f.paused,
    disabled: f.disabled,
    method: type === "http" || type === "" ? f.method.trim() : "",
    headers: push ? {} : parseHeaders(f.headers),
    body: push ? "" : f.body,
    insecure: !push && f.insecure,
    dns: type === "dns" ? create(DNSQuerySchema, { name: f.dnsName.trim(), type: f.dnsType.trim() }) : undefined,
    token: push ? f.token.trim() : "",
    grace: push ? parseDuration("Grace", f.grace) : undefined,
    conditions: push ? [] : lines(f.conditions),
    failureThreshold: parseCount("Failure threshold", f.failureThreshold),
    successThreshold: parseCount("Success threshold", f.successThreshold),
    client:
      push || !(client.proxy || client.dnsResolver || client.tls || client.ssh)
        ? undefined
        : create(ClientOptionsSchema, client),
    alerts: f.alerts.map((a, i) => {
      const target = a.to.startsWith(TARGET_PREFIX) ? a.to.slice(TARGET_PREFIX.length) : ""
      return create(AlertSchema, {
        type: target ? "" : a.to,
        target,
        failureThreshold: parseCount(`Alert ${i + 1} failure threshold`, a.failureThreshold),
        successThreshold: parseCount(`Alert ${i + 1} success threshold`, a.successThreshold),
        // Unset means send, so only a "no" is sent.
        sendOnResolved: a.sendOnResolved ? undefined : false,
        description: a.description.trim(),
      })
    }),
  })
}

export class FieldError extends Error {}

function lines(s: string): string[] {
  return s
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean)
}

function parseLinks(s: string) {
  return lines(s).map((l, i) => {
    const at = l.search(/\s+\S+$/)
    if (at < 0) throw new FieldError(`Links, line ${i + 1}: give a name, then the URL`)
    return create(LinkSchema, { name: l.slice(0, at).trim(), url: l.slice(at).trim() })
  })
}

function parseHeaders(s: string): Record<string, string> {
  const out = new Map<string, string>()
  lines(s).forEach((l, i) => {
    const at = l.indexOf(":")
    if (at <= 0) throw new FieldError(`Headers, line ${i + 1}: write it as Name: value`)
    out.set(l.slice(0, at).trim(), l.slice(at + 1).trim())
  })
  return Object.fromEntries(out)
}

function parseCount(label: string, s: string): number {
  if (!s.trim()) return 0
  const n = Number(s)
  if (!Number.isInteger(n) || n < 1) throw new FieldError(`${label}: must be a whole number of at least 1`)
  return n
}

const UNITS: Record<string, number> = { ms: 1e-3, s: 1, m: 60, h: 3600 }

// Go duration syntax, as the config file takes: "30s", "1m30s", "500ms".
// Empty is unset, so the API applies its default.
export function parseDuration(label: string, s: string): Duration | undefined {
  s = s.trim()
  if (!s) return undefined
  const parts = [...s.matchAll(/(\d+(?:\.\d+)?)(ms|s|m|h)/g)]
  if (!parts.length || parts.map((p) => p[0]).join("") !== s) {
    throw new FieldError(`${label}: "${s}" isn't a duration like 30s, 5m or 1h30m`)
  }
  const ms = Math.round(parts.reduce((sum, p) => sum + Number(p[1]) * UNITS[p[2]], 0) * 1000)
  return create(DurationSchema, { seconds: BigInt(Math.floor(ms / 1000)), nanos: (ms % 1000) * 1e6 })
}

export function formatDuration(d: Duration | undefined): string {
  if (!d) return ""
  const ms = Number(d.seconds) * 1000 + Math.round(d.nanos / 1e6)
  if (ms === 0) return ""
  if (ms % 1000) return `${ms}ms`
  let s = ms / 1000
  const h = Math.floor(s / 3600)
  s -= h * 3600
  const m = Math.floor(s / 60)
  s -= m * 60
  return `${h ? `${h}h` : ""}${m ? `${m}m` : ""}${s ? `${s}s` : ""}`
}
