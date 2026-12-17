"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { useState } from "react"
import { useForm } from "react-hook-form"
import { z } from "zod"
import { type CreateDialogProps, formFields } from "@/components/config-form"
import { CreateDialog, CreateForm } from "@/components/create-dialog"
import { emptyEndpoint, keyFromName } from "@/lib/endpoint-form"
import { keyField, REQUIRED } from "@/lib/form-fields"
import { saveEndpoint } from "./actions"

const schema = z.object({
  name: z.string().trim().min(1, REQUIRED),
  key: keyField,
  url: z
    .string()
    .trim()
    .min(1, REQUIRED)
    .regex(/^https?:\/\/\S+$/i, "An http:// or https:// URL"),
})

type Fields = z.infer<typeof schema>

const { TextField } = formFields<Fields>()

// Creates an HTTP endpoint with the endpoint form's defaults, on the given
// site.
export function NewEndpointDialog({ site, ...props }: CreateDialogProps & { site: string }) {
  return (
    <CreateDialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title="New endpoint"
      description={`Checks the URL every minute and expects status 200${site ? `. It belongs to site ${site}` : ""}. Edit the endpoint afterwards for other check types and settings.`}
    >
      <NewEndpointForm site={site} {...props} />
    </CreateDialog>
  )
}

function NewEndpointForm({ site, name, onCreated }: CreateDialogProps & { site: string }) {
  const form = useForm<Fields>({
    resolver: zodResolver(schema),
    defaultValues: { name, key: keyFromName(name), url: "" },
    mode: "onTouched",
  })
  const [keyFollowsName, setKeyFollowsName] = useState(true)
  return (
    <CreateForm
      form={form}
      save={(f) => saveEndpoint({ ...emptyEndpoint, ...f, site }, { create: true, inline: true })}
      onSaved={(f) => onCreated({ key: f.key.trim(), label: f.name.trim(), detail: site ? `site ${site}` : undefined })}
    >
      <TextField
        name="name"
        label="Name"
        onValueChange={(n) => {
          if (keyFollowsName) form.setValue("key", keyFromName(n), { shouldValidate: form.formState.isSubmitted })
        }}
      />
      <TextField name="key" label="Key" hint="Generated from the name." onValueChange={(k) => setKeyFollowsName(k === "")} />
      <TextField name="url" label="URL" placeholder="https://example.com/health" />
    </CreateForm>
  )
}
