import { create } from "@bufbuild/protobuf"
import { type Dashboard, DashboardSchema } from "@argus/protos/dashboards"
import { Visibility } from "@argus/protos/common"
import type { Option } from "@/components/config-form"
import { z } from "zod"
import { fromRange, toRange } from "./convert"
import { keyField, lines, siteField } from "./form-fields"
import { RANGES, type Range } from "./types"
import { canonicalRefs } from "./refs"

// The config editor's dashboard form, as plain strings and booleans like the
// endpoint form. Text list fields are one entry per line.
export const dashboardSchema = z.object({
  key: keyField,
  title: z.string(),
  description: z.string(),
  site: siteField,
  visibility: z.enum(["public", "private"]),
  sections: z.array(
    z.object({
      title: z.string(),
      endpoints: z.array(z.string()).min(1, "Add an endpoint, or remove the section"),
    }),
  ),
  allowedGroups: z.string(),
  defaultRange: z.enum(RANGES),
  customCss: z.string(),
  unlisted: z.boolean(),
})

export type DashboardFields = z.infer<typeof dashboardSchema>

export const VISIBILITY_OPTIONS: Option[] = [
  { value: "public", label: "Public", description: "Anyone can view it." },
  { value: "private", label: "Private", description: "Only signed-in users can view it." },
]

const RANGE_LABELS: Record<Range, string> = {
  "24h": "24 hours",
  "7d": "7 days",
  "30d": "30 days",
  "90d": "90 days",
  "1y": "1 year",
}

export const RANGE_OPTIONS: Option[] = RANGES.map((r) => ({ value: r, label: RANGE_LABELS[r], description: "" }))

export const emptyDashboard: DashboardFields = {
  key: "",
  title: "",
  description: "",
  site: "",
  visibility: "public",
  sections: [{ title: "", endpoints: [] }],
  allowedGroups: "",
  defaultRange: "7d",
  customCss: "",
  unlisted: false,
}

// endpoints holds every endpoint's canonical ref.
export function dashboardToFields(d: Dashboard, endpoints: Set<string>): DashboardFields {
  return {
    key: d.key,
    title: d.title,
    description: d.description,
    site: d.site,
    visibility: d.visibility === Visibility.PRIVATE ? "private" : "public",
    sections: d.sections.map((s) => ({ title: s.title, endpoints: canonicalRefs(d.site, s.endpointKeys, endpoints) })),
    allowedGroups: d.allowedGroups.join("\n"),
    defaultRange: fromRange(d.defaultRange),
    customCss: d.customCss,
    unlisted: d.unlisted,
  }
}

export function fieldsToDashboard(f: DashboardFields): Dashboard {
  const isPrivate = f.visibility === "private"
  return create(DashboardSchema, {
    key: f.key.trim(),
    title: f.title.trim(),
    description: f.description.trim(),
    site: f.site.trim(),
    visibility: isPrivate ? Visibility.PRIVATE : Visibility.PUBLIC,
    sections: f.sections.map((s) => ({ title: s.title.trim(), endpointKeys: s.endpoints })),
    allowedGroups: isPrivate ? lines(f.allowedGroups) : [],
    defaultRange: toRange(f.defaultRange),
    customCss: f.customCss.trim(),
    unlisted: f.unlisted,
  })
}
