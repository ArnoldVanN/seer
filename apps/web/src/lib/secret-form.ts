import { z } from "zod"
import { REQUIRED } from "./form-fields"

// The server's rule for secret names.
const NAME = /^[A-Za-z_][A-Za-z0-9_]*$/

export const secretSchema = z.object({
  name: z.string().trim().regex(NAME, "Use letters, digits and _, not starting with a digit"),
  // A site's key, or "" for the deployment's secrets.
  site: z.string(),
  value: z.string().min(1, REQUIRED),
})

export type SecretFields = z.infer<typeof secretSchema>

export const secretScope = (site: string) => (site ? `site ${site}` : "deployment")
