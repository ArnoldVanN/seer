import type { Item } from "@seer/protos/items"
import type { KeyOption } from "@/components/config-form"

export function endpointOptions(endpoints: Item[]): KeyOption[] {
  return endpoints.map((e) => ({
    key: e.key,
    label: e.name,
    detail: e.site && `site ${e.site}`,
    badge: e.enabled ? undefined : "Disabled",
  }))
}
