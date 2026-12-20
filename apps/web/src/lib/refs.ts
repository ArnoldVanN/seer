// An item's ref: its key at the top level, or site/key for a site's item.
export const refOf = (site: string, key: string) => (site ? `${site}/${key}` : key)

// The ref as URL path segments, for the catch-all routes.
export const refPath = (ref: string) => ref.split("/").map(encodeURIComponent).join("/")

export const refFromSegments = (segments: string[]) => segments.join("/")

// The site and key that a catch-all route's segments name, or null when
// there are more than two segments.
export function parseRef(segments: string[]): { site: string; key: string } | null {
  if (segments.length === 1) return { site: "", key: segments[0] }
  if (segments.length === 2) return { site: segments[0], key: segments[1] }
  return null
}

// The canonical refs of the items.
export const refSet = (items: { site: string; key: string }[]) => new Set(items.map((i) => refOf(i.site, i.key)))

// The canonical refs that refs in an item of site name, given every item's
// canonical ref. A bare key names the site's own item when the site has an
// item with that key, and the top-level item otherwise.
export function canonicalRefs(site: string, refs: string[], existing: Set<string>): string[] {
  return refs.map((r) => (site && !r.includes("/") && existing.has(refOf(site, r)) ? refOf(site, r) : r))
}
