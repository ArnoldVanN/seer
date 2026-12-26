import { create } from "@bufbuild/protobuf"
import { type Link, LinkSchema } from "@argus/protos/common"
import { z } from "zod"

export const REQUIRED = "Required"

const KEY = /^[a-z0-9][a-z0-9_-]*$/
const KEY_MESSAGE = "Lowercase letters, digits, - and _ only, starting with a letter or digit"

export const keyField = z.string().trim().min(1, REQUIRED).regex(KEY, KEY_MESSAGE)
export const siteField = z
  .string()
  .trim()
  .refine((s) => !s || KEY.test(s), KEY_MESSAGE)

// A key generated from a name: "Payments API" becomes "payments-api".
export function keyFromName(name: string): string {
  return name
    .normalize("NFKD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9_-]+/g, "-")
    .replace(/^[-_]+|-+$/g, "")
}

// Thrown by the form-to-proto conversions on input the API would misread.
export class FieldError extends Error {}

// The non-empty lines of a multiline field, trimmed.
export function lines(s: string): string[] {
  return s
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean)
}

// Checks a field with the same parser the form-to-proto conversion uses, so
// the client and the server agree on what's valid.
export const parses = (parse: (s: string) => unknown) => (s: string) => {
  try {
    parse(s)
    return true
  } catch {
    return false
  }
}

// Links, one per line: the name, then the URL after the last space.
export function parseLinks(s: string, label = "Links") {
  return lines(s).map((l, i) => {
    const at = l.search(/\s+\S+$/)
    if (at < 0) throw new FieldError(`${label}, line ${i + 1}: give a name, then the URL`)
    return create(LinkSchema, { name: l.slice(0, at).trim(), url: l.slice(at).trim() })
  })
}

export const linksToText = (links: Link[]) => links.map((l) => `${l.name} ${l.url}`).join("\n")

export const linksField = z.string().refine(parses(parseLinks), "Each line needs a name, then the URL")

// Describes how a credential field's pasted value is saved. what is the
// value's name, such as "URL". secrets reports whether argus has a secrets
// store, and propose whether the form proposes to a repository.
export function secretHint(what: string, secrets: boolean, propose: boolean): string | false {
  if (propose)
    return `Argus stores a pasted ${what} as a secret, and the repository gets a \${secret:NAME} reference to it.`
  if (secrets)
    return `Argus stores a pasted ${what} as an encrypted secret, and the form then shows its \${secret:NAME} reference.`
  return false
}
