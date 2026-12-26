import type { Item } from "@argus/protos/items"
import type { Option } from "@/components/config-form"

// Every site an incident can be posted on. The implicit site of a config
// without sites answers every hostname.
export function siteOptions(sites: Item[]): Option[] {
  return sites.map((s) => ({
    value: s.key,
    label: s.key,
    description: s.implicit ? "Every hostname" : s.hosts.join(", "),
  }))
}
