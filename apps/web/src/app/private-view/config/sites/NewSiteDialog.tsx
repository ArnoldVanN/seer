"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { useForm } from "react-hook-form"
import { type CreateDialogProps, formFields } from "@/components/config-form"
import { CreateDialog, CreateForm } from "@/components/create-dialog"
import { keyFromName } from "@/lib/form-fields"
import { emptySite, siteFieldsSchema } from "@/lib/site-form"
import { saveSite } from "./actions"
import { useProposesNew } from "../git-mode"

const schema = siteFieldsSchema.pick({ key: true, hosts: true })

type Fields = { key: string; hosts: string }

const { TextField } = formFields<Fields>()

export function NewSiteDialog(props: CreateDialogProps) {
  return (
    <CreateDialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title="New site"
      description="Creates a site with the top-level branding that lists the dashboards that belong to it. Edit the site afterwards for its tab order, branding and access."
    >
      <NewSiteForm {...props} />
    </CreateDialog>
  )
}

function NewSiteForm({ name, onCreated }: CreateDialogProps) {
  const propose = useProposesNew()
  const form = useForm<Fields>({
    resolver: zodResolver(schema),
    defaultValues: { key: keyFromName(name), hosts: "" },
    mode: "onTouched",
  })
  return (
    <CreateForm
      form={form}
      save={(f) => saveSite({ ...emptySite, ...f }, { create: true, inline: true, propose })}
      onSaved={(f) => onCreated({ key: f.key.trim(), label: f.key.trim() })}
    >
      <TextField name="key" label="Key" hint="Dashboards and endpoints with this key as their site belong to it." />
      <TextField
        name="hosts"
        label="Hosts"
        multiline
        mono
        hint="Hostnames the site answers on, one per line, such as status.example.com."
      />
    </CreateForm>
  )
}
