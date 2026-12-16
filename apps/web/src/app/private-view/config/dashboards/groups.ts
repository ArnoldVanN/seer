import type { Item } from "@seer/protos/admin"

// The endpoint groups on each site, sorted, keyed by site ("" for the top
// level).
export function groupsBySite(endpoints: Item[]): Record<string, string[]> {
  const out: Record<string, Set<string>> = {}
  for (const e of endpoints) {
    if (e.group) (out[e.site] ??= new Set()).add(e.group)
  }
  return Object.fromEntries(Object.entries(out).map(([site, groups]) => [site, [...groups].sort()]))
}
