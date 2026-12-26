import { create } from "@bufbuild/protobuf"
import { timestampDate, timestampFromDate } from "@bufbuild/protobuf/wkt"
import {
  type MaintenanceWindow,
  MaintenanceWindowSchema,
  OnceScheduleSchema,
  WeeklyScheduleSchema,
} from "@argus/protos/maintenance"
import { z } from "zod"
import { formatDuration, parseDuration } from "./endpoint-form"
import { FieldError, keyField, REQUIRED, siteField } from "./form-fields"
import { canonicalRefs } from "./refs"

export const WEEKDAYS = [
  { value: "monday", label: "Mon" },
  { value: "tuesday", label: "Tue" },
  { value: "wednesday", label: "Wed" },
  { value: "thursday", label: "Thu" },
  { value: "friday", label: "Fri" },
  { value: "saturday", label: "Sat" },
  { value: "sunday", label: "Sun" },
]

const MAX_WEEKLY_HOURS = 168

// A datetime-local input's value, with or without seconds.
const LOCAL_TIME = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2}))?$/

function validZone(tz: string): boolean {
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: tz })
    return true
  } catch {
    return false
  }
}

// The config editor's maintenance window form. start and end are
// datetime-local values for a one-off window, in timezone. A weekly window
// uses days, time and duration, with time in timezone. The API stores no
// timezone for a one-off window, only the instants.
export const maintenanceSchema = z
  .object({
    key: keyField,
    title: z.string(),
    description: z.string(),
    site: siteField,
    endpoints: z.array(z.string()).min(1, "Pick at least one endpoint"),
    schedule: z.enum(["once", "weekly"]),
    timezone: z
      .string()
      .trim()
      .min(1, REQUIRED)
      .refine(validZone, "Not a timezone. Use an IANA name, such as Europe/Amsterdam or UTC"),
    start: z.string(),
    end: z.string(),
    days: z.array(z.string()),
    time: z.string(),
    duration: z.string(),
  })
  .superRefine((f, ctx) => {
    const issue = (path: string, message: string) => ctx.addIssue({ code: "custom", path: [path], message })
    if (f.schedule === "once") {
      if (!LOCAL_TIME.test(f.start)) issue("start", REQUIRED)
      else if (f.end && !LOCAL_TIME.test(f.end)) issue("end", "Pick a date and time")
      else if (f.end && validZone(f.timezone) && toInstant(f.end, f.timezone) <= toInstant(f.start, f.timezone)) {
        issue("end", "Must be after the start")
      }
      return
    }
    if (!/^\d{2}:\d{2}$/.test(f.time)) issue("time", REQUIRED)
    const d = parseDurationSafe(f.duration)
    if (!f.duration.trim()) issue("duration", REQUIRED)
    else if (d === undefined) issue("duration", "Use a duration like 30m or 1h30m")
    else if (d <= 0 || d > MAX_WEEKLY_HOURS * 3600) issue("duration", `Up to ${MAX_WEEKLY_HOURS}h`)
  })

export type MaintenanceFields = z.infer<typeof maintenanceSchema>

function parseDurationSafe(s: string): number | undefined {
  try {
    const d = parseDuration("", s)
    return d ? Number(d.seconds) + d.nanos / 1e9 : undefined
  } catch {
    return undefined
  }
}

export const emptyMaintenance: MaintenanceFields = {
  key: "",
  title: "",
  description: "",
  site: "",
  endpoints: [],
  schedule: "once",
  timezone: "UTC",
  start: "",
  end: "",
  days: [],
  time: "",
  duration: "",
}

// The UTC offset of tz at the instant, in milliseconds.
function zoneOffset(at: number, tz: string): number {
  const parts = Object.fromEntries(
    new Intl.DateTimeFormat("en-US", {
      timeZone: tz,
      hourCycle: "h23",
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
    })
      .formatToParts(new Date(at))
      .map((p) => [p.type, p.value]),
  )
  const wall = Date.UTC(+parts.year, +parts.month - 1, +parts.day, +parts.hour, +parts.minute, +parts.second)
  return wall - Math.floor(at / 1000) * 1000
}

// The instant a datetime-local value names in tz. Its offset is looked up
// twice, so a time near a DST change uses the offset in effect at that time.
export function toInstant(local: string, tz: string): Date {
  const m = local.match(LOCAL_TIME)
  if (!m) throw new FieldError(`"${local}" isn't a date and time`)
  const wall = Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5], +(m[6] ?? 0))
  const guess = wall - zoneOffset(wall, tz)
  return new Date(wall - zoneOffset(guess, tz))
}

// The datetime-local value for the instant in tz.
export function toLocal(at: Date, tz: string): string {
  const shifted = new Date(at.getTime() + zoneOffset(at.getTime(), tz))
  return shifted.toISOString().slice(0, 16)
}

// The fields with a one-off window's start and end moved to tz, naming the
// same instants. Weekly fields are unchanged, since their timezone is part
// of the schedule.
export function inZone(f: MaintenanceFields, tz: string): MaintenanceFields {
  if (f.schedule !== "once" || !validZone(f.timezone) || !validZone(tz)) return f
  const move = (local: string) => (LOCAL_TIME.test(local) ? toLocal(toInstant(local, f.timezone), tz) : local)
  return { ...f, timezone: tz, start: move(f.start), end: move(f.end) }
}

// A one-off window's times are shown in UTC, until the form moves them to the
// browser's timezone.
// endpoints holds every endpoint's canonical ref.
export function maintenanceToFields(w: MaintenanceWindow, endpoints: Set<string>): MaintenanceFields {
  const base = {
    ...emptyMaintenance,
    key: w.key,
    title: w.title,
    description: w.description,
    site: w.site,
    endpoints: canonicalRefs(w.site, w.endpointKeys, endpoints),
  }
  if (w.schedule.case === "weekly") {
    const s = w.schedule.value
    return {
      ...base,
      schedule: "weekly",
      timezone: s.timezone || "UTC",
      days: s.days.map((d) => WEEKDAYS.find((w) => w.value.startsWith(d.toLowerCase().slice(0, 3)))?.value ?? d),
      time: s.start,
      duration: formatDuration(s.duration),
    }
  }
  const s = w.schedule.case === "once" ? w.schedule.value : undefined
  return {
    ...base,
    start: s?.start ? toLocal(timestampDate(s.start), "UTC") : "",
    end: s?.end ? toLocal(timestampDate(s.end), "UTC") : "",
  }
}

export function fieldsToMaintenance(f: MaintenanceFields): MaintenanceWindow {
  const w = create(MaintenanceWindowSchema, {
    key: f.key.trim(),
    title: f.title.trim(),
    description: f.description.trim(),
    site: f.site.trim(),
    endpointKeys: f.endpoints,
  })
  const tz = f.timezone.trim()
  if (f.schedule === "weekly") {
    // Every day is sent as no days, as the API returns it.
    const days = f.days.length === WEEKDAYS.length ? [] : WEEKDAYS.map((d) => d.value).filter((d) => f.days.includes(d))
    w.schedule = {
      case: "weekly",
      value: create(WeeklyScheduleSchema, {
        days,
        start: f.time,
        duration: parseDuration("Duration", f.duration),
        timezone: tz === "UTC" ? "" : tz,
      }),
    }
  } else {
    w.schedule = {
      case: "once",
      value: create(OnceScheduleSchema, {
        start: timestampFromDate(toInstant(f.start, tz)),
        end: f.end ? timestampFromDate(toInstant(f.end, tz)) : undefined,
      }),
    }
  }
  return w
}

const dateFormat = (tz: string) =>
  new Intl.DateTimeFormat("en-GB", { timeZone: tz, dateStyle: "medium", timeStyle: "short" })

// A one-line summary of the schedule, for the windows table. One-off times
// are in UTC, since the table is rendered on the server.
export function describeSchedule(w: MaintenanceWindow): string {
  if (w.schedule.case === "weekly") {
    const s = w.schedule.value
    const days = s.days.length
      ? s.days.map((d) => WEEKDAYS.find((w) => w.value.startsWith(d.toLowerCase().slice(0, 3)))?.label ?? d).join(", ")
      : "Every day"
    return `${days} at ${s.start} ${s.timezone || "UTC"}, for ${formatDuration(s.duration)}`
  }
  if (w.schedule.case === "once") {
    const s = w.schedule.value
    const fmt = dateFormat("UTC")
    const start = s.start ? fmt.format(timestampDate(s.start)) : "?"
    return s.end
      ? `${start} to ${fmt.format(timestampDate(s.end))} UTC`
      : `From ${start} UTC, until deleted or given an end`
  }
  return ""
}

export type WindowState = "Active" | "Scheduled" | "Ended"

// Whether a one-off window is in progress, still to come or over. Weekly
// windows recur, so they're always scheduled.
export function windowState(w: MaintenanceWindow, now: Date): WindowState {
  if (w.schedule.case !== "once") return "Scheduled"
  const { start, end } = w.schedule.value
  if (end && timestampDate(end) <= now) return "Ended"
  if (start && timestampDate(start) <= now) return "Active"
  return "Scheduled"
}
