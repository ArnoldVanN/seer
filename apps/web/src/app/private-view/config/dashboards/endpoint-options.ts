import type { Item } from "@argus/protos/items"
import type { KeyOption } from "@/components/config-form"
import { refOf } from "@/lib/refs"

export function endpointOptions(endpoints: Item[]): KeyOption[] {
  return endpoints.map((e) => ({
    key: refOf(e.site, e.key),
    label: e.name,
    detail: e.site && `site ${e.site}`,
    badge: e.enabled ? undefined : "Disabled",
  }))
}
