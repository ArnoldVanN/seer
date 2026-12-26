"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { useRouter } from "next/navigation"
import { useForm } from "react-hook-form"
import { formFields } from "@/components/config-form"
import { CreateDialog, CreateForm } from "@/components/create-dialog"
import { type SecretFields, secretSchema, secretScope } from "@/lib/secret-form"
import { saveSecret } from "./actions"

const { TextField, SiteField } = formFields<SecretFields>()

type Props = {
  open: boolean
  onOpenChange: (open: boolean) => void
} & (
  | { sites: string[]; replace?: undefined }
  // Replaces the value of this secret.
  | { replace: { site: string; name: string }; sites?: undefined }
)

export function SecretDialog({ open, onOpenChange, sites, replace }: Props) {
  return (
    <CreateDialog
      open={open}
      onOpenChange={onOpenChange}
      title={replace ? `Replace ${replace.name}` : "New secret"}
      description={
        replace
          ? `Definitions in the ${secretScope(replace.site)} scope that reference \${secret:${replace.name}} use the new value from their next check or alert.`
          : "Definitions reference it as ${secret:NAME}. The value can't be read back."
      }
    >
      <SecretForm sites={sites ?? []} replace={replace} onDone={() => onOpenChange(false)} />
    </CreateDialog>
  )
}

function SecretForm({
  sites,
  replace,
  onDone,
}: {
  sites: string[]
  replace?: { site: string; name: string }
  onDone: () => void
}) {
  const router = useRouter()
  const form = useForm<SecretFields>({
    resolver: zodResolver(secretSchema),
    defaultValues: { name: replace?.name ?? "", site: replace?.site ?? "", value: "" },
    mode: "onTouched",
  })
  return (
    <CreateForm
      form={form}
      save={(f) => saveSecret(f, { create: !replace })}
      onSaved={() => {
        onDone()
        router.refresh()
      }}
      submit={replace ? { idle: "Replace value", pending: "Replacing…" } : undefined}
    >
      {!replace && (
        <>
          <TextField
            name="name"
            label="Name"
            mono
            autoComplete="off"
            hint="Letters, digits and _, such as SLACK_WEBHOOK."
          />
          <SiteField
            name="site"
            label="Site"
            sites={sites}
            hint="A site's secret is only for that site's definitions. Without a site, it's the deployment's secret, for definitions without a site and for everything in argus's config files and the deployment repository."
          />
        </>
      )}
      <TextField name="value" label="Value" multiline mono autoComplete="off" />
    </CreateForm>
  )
}
