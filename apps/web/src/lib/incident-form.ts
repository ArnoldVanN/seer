import { timestampFromDate } from "@bufbuild/protobuf/wkt"
import { IncidentKind } from "@argus/protos/common"
import { z } from "zod"
import { fromIncidentStatus } from "./convert"
import { REQUIRED } from "./form-fields"
import { toInstant, toLocal } from "./maintenance-form"
import { INCIDENT_STATUSES, type IncidentStatus, type IncidentView } from "./types"

// Limits the API enforces.
const MAX_TITLE = 200
const MAX_MESSAGE = 10000

const LOCAL_TIME = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2})?$/

const title = z.string().trim().min(1, REQUIRED).max(MAX_TITLE, `Up to ${MAX_TITLE} characters`)
const message = z.string().trim().min(1, REQUIRED).max(MAX_MESSAGE, `Up to ${MAX_MESSAGE} characters`)
// A datetime-local value in the form's timezone, or empty.
const time = z.string().refine((s) => !s || LOCAL_TIME.test(s), "Pick a date and time")
// none is an announcement's update without a status. Select items can't
// have an empty value.
const status = z.enum([...INCIDENT_STATUSES, "none"])

export type StatusField = z.infer<typeof status>

// The browser's timezone once the form has mounted, UTC in the server render.
const zone = z.string()

// emptyStart is the start an empty start field stands for, or null when the
// start isn't known here.
const endAfterStart = (
  f: { start: string; end: string; timezone: string },
  ctx: z.RefinementCtx,
  emptyStart: Date | null,
) => {
  if (!f.end || !LOCAL_TIME.test(f.end)) return
  const start = f.start && LOCAL_TIME.test(f.start) ? toInstant(f.start, f.timezone) : emptyStart
  if (!start) return
  if (toInstant(f.end, f.timezone) <= start)
    ctx.addIssue({ code: "custom", path: ["end"], message: "Must be after the start" })
}

export const newIncidentSchema = z
  .object({
    site: z.string().min(1, REQUIRED),
    kind: z.enum(["incident", "announcement"]),
    title,
    endpoints: z.array(z.string()),
    status,
    message,
    timezone: zone,
    start: time,
    end: time,
    // Emails the first update to the site's subscribers.
    notify: z.boolean(),
  })
  .superRefine((f, ctx) => {
    if (f.kind === "incident" && f.status === "none")
      ctx.addIssue({ code: "custom", path: ["status"], message: REQUIRED })
    if (f.kind === "announcement") endAfterStart(f, ctx, new Date())
  })

export type NewIncidentFields = z.infer<typeof newIncidentSchema>

export const emptyIncident = (site: string): NewIncidentFields => ({
  site,
  kind: "incident",
  title: "",
  endpoints: [],
  status: "investigating",
  message: "",
  timezone: "UTC",
  start: "",
  end: "",
  notify: true,
})

export const detailsSchema = z
  .object({
    kind: z.enum(["incident", "announcement"]),
    title,
    endpoints: z.array(z.string()),
    timezone: zone,
    // Empty keeps the current start. The form sends it only once it's
    // changed, since its value is cut to the minute.
    start: time,
    end: time,
  })
  .superRefine((f, ctx) => endAfterStart(f, ctx, null))

export type DetailsFields = z.infer<typeof detailsSchema>

// endpoints are the incident's endpoint keys as canonical refs. Times are
// in UTC until the form moves them to the browser's timezone.
export function detailsFields(i: IncidentView, endpoints: string[]): DetailsFields {
  return {
    kind: i.kind,
    title: i.title,
    endpoints,
    timezone: "UTC",
    start: toLocal(new Date(i.startedAt), "UTC"),
    end: i.endsAt ? toLocal(new Date(i.endsAt), "UTC") : "",
  }
}

export const updateSchema = z.object({
  status,
  message,
  timezone: zone,
  // Empty is now for a new update, and keeps an edited update's time.
  postedAt: time,
  // New updates only: emails the update to the site's subscribers.
  notify: z.boolean(),
})

export type UpdateFields = z.infer<typeof updateSchema>

// The status a new update starts from: the incident's, or for a resolved
// incident, investigating again.
export function nextStatus(i: IncidentView): StatusField {
  if (i.kind === "announcement") return "none"
  return i.status && i.status !== "resolved" ? i.status : "investigating"
}

export const instant = (local: string, tz: string) => (local ? timestampFromDate(toInstant(local, tz)) : undefined)

export const kindToProto = (k: NewIncidentFields["kind"]) =>
  k === "announcement" ? IncidentKind.ANNOUNCEMENT : IncidentKind.INCIDENT

export const statusToProto = (s: StatusField) => fromIncidentStatus(s === "none" ? null : s)

export const statusField = (s: IncidentStatus | null): StatusField => s ?? "none"

// The fields with their times moved from the form's timezone to tz, naming
// the same instants.
export function moveTimes<T extends { timezone: string }>(f: T, keys: (keyof T)[], tz: string): T {
  const out = { ...f, timezone: tz }
  for (const k of keys) {
    const v = f[k]
    if (typeof v === "string" && LOCAL_TIME.test(v)) (out[k] as string) = toLocal(toInstant(v, f.timezone), tz)
  }
  return out
}
