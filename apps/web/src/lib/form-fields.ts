import { z } from "zod"

export const REQUIRED = "Required"

const KEY = /^[a-z0-9][a-z0-9_-]*$/
const KEY_MESSAGE = "Lowercase letters, digits, - and _ only, starting with a letter or digit"

export const keyField = z.string().trim().min(1, REQUIRED).regex(KEY, KEY_MESSAGE)
export const siteField = z.string().trim().refine((s) => !s || KEY.test(s), KEY_MESSAGE)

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
