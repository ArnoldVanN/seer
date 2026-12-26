import { Source } from "@argus/protos/items"

// Where a config row is defined: the editor's database rows, argus's file in
// the GitOps repository, or the config files, which can only be edited there.
export type RowOrigin = "editor" | "repo" | "config"

export function rowOrigin(source: Source, repo: string): RowOrigin {
  if (source === Source.API) return "editor"
  return repo ? "repo" : "config"
}
