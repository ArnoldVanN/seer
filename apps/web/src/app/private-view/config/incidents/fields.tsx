"use client"

import { useEffect } from "react"
import type { FieldValues, Path, UseFormReturn } from "react-hook-form"
import type { Option } from "@/components/config-form"
import { moveTimes } from "@/lib/incident-form"
import { statusLabel } from "@/lib/incidents"
import { INCIDENT_STATUSES } from "@/lib/types"

export const KIND_OPTIONS: Option[] = [
  {
    value: "incident",
    label: "Incident",
    description: "Something is wrong. Updates move it from investigating to resolved.",
  },
  {
    value: "announcement",
    label: "Announcement",
    description: "A notice for visitors, shown until it's ended or reaches its end time.",
  },
]

export const INCIDENT_STATUS_OPTIONS: Option[] = INCIDENT_STATUSES.map((s) => ({
  value: s,
  label: statusLabel("incident", s),
  description: "",
}))

// An announcement's update has no status, or ends the announcement.
export const ANNOUNCEMENT_STATUS_OPTIONS: Option[] = [
  { value: "none", label: "Update", description: "Keeps the announcement shown." },
  { value: "resolved", label: "End announcement", description: "Stops showing it on the status pages." },
]

// The server renders times in UTC. Once mounted, the form moves them to the
// browser's timezone, naming the same instants.
export function useBrowserZone<T extends FieldValues & { timezone: string }>(
  form: UseFormReturn<T>,
  times: (keyof T)[],
) {
  useEffect(() => {
    const browser = Intl.DateTimeFormat().resolvedOptions().timeZone
    if (browser && !form.formState.isDirty) form.reset(moveTimes(form.getValues() as T, times, browser) as T)
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once, on mount
  }, [form])
}

export const zoneHint = (tz: string) => (tz === "UTC" ? "In UTC." : `In your timezone, ${tz}.`)

export type FieldName<T extends FieldValues> = Path<T>
