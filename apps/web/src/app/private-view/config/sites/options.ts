import type { Item } from "@argus/protos/items"
import type { KeyOption } from "@/components/config-form"
import { refOf } from "@/lib/refs"

export function dashboardOptions(dashboards: Item[]): KeyOption[] {
  return dashboards.map((d) => ({
    key: refOf(d.site, d.key),
    label: d.name,
    detail: d.site ? `site ${d.site}` : undefined,
  }))
}

// Keys of the sites a dashboard or endpoint can belong to. The implicit site
// is left out: in a config without sites, everything is on the top level.
export function siteKeys(sites: Item[]): string[] {
  return sites.filter((s) => !s.implicit).map((s) => s.key)
}

// The hosts of every site but the one being edited, to their site keys.
export function takenHosts(sites: Item[], editing?: string): Record<string, string> {
  return Object.fromEntries(sites.filter((s) => s.key !== editing).flatMap((s) => s.hosts.map((h) => [h, s.key])))
}
