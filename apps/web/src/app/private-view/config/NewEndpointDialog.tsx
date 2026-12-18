"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { useMemo, useState } from "react"
import { useForm, useWatch } from "react-hook-form"
import { z } from "zod"
import { type CreateDialogProps, formFields } from "@/components/config-form"
import { CreateDialog, CreateForm } from "@/components/create-dialog"
import { duration, emptyEndpoint, keyFromName, requiredDuration } from "@/lib/endpoint-form"
import { keyField, REQUIRED } from "@/lib/form-fields"
import { applyTemplate, type TemplateOption, urlExample, urlFitsType } from "@/lib/template-form"
import { saveEndpoint } from "./actions"
import { useProposesNew } from "./git-mode"

type Fields = {
  template: string
  name: string
  key: string
  url: string
  dnsName: string
  token: string
  interval: string
  timeout: string
}

const { TextField, SelectField } = formFields<Fields>()

// The template picked first, when it exists.
const DEFAULT_TEMPLATE = "website"

function schemaFor(templates: TemplateOption[], propose: boolean) {
  return z
    .object({
      template: z.string(),
      name: z.string().trim().min(1, REQUIRED),
      key: keyField,
      url: z.string(),
      dnsName: z.string(),
      token: z.string(),
      interval: requiredDuration,
      timeout: duration,
    })
    .superRefine((f, ctx) => {
      const type = templates.find((t) => t.key === f.template)?.fields.type
      if (type !== "push" && !f.url.trim()) ctx.addIssue({ code: "custom", path: ["url"], message: REQUIRED })
      else if (type !== "push" && !urlFitsType(type ?? "", f.url)) {
        ctx.addIssue({ code: "custom", path: ["url"], message: `Use a URL like ${urlExample(type ?? "")}` })
      }
      if (type === "dns" && !f.dnsName.trim()) ctx.addIssue({ code: "custom", path: ["dnsName"], message: REQUIRED })
      if (type === "push" && propose && !f.token.trim()) ctx.addIssue({ code: "custom", path: ["token"], message: REQUIRED })
      if (type !== "push" && !f.timeout.trim()) ctx.addIssue({ code: "custom", path: ["timeout"], message: REQUIRED })
    })
}

// Creates an endpoint from a check template, on the given site. Without
// templates it uses the endpoint form's defaults.
export function NewEndpointDialog({ site, templates, ...props }: CreateDialogProps & { site: string; templates: TemplateOption[] }) {
  return (
    <CreateDialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title="New endpoint"
      description={`${templates.length ? "Copies the check settings from a template" : "Uses the endpoint form's defaults"}${site ? `. It belongs to site ${site}` : ""}. Edit the endpoint afterwards for more settings.`}
    >
      <NewEndpointForm site={site} templates={templates} {...props} />
    </CreateDialog>
  )
}

function NewEndpointForm({
  site,
  templates,
  name,
  onCreated,
}: CreateDialogProps & { site: string; templates: TemplateOption[] }) {
  const propose = useProposesNew()
  const schema = useMemo(() => schemaFor(templates, propose), [templates, propose])
  const initial = templates.find((t) => t.key === DEFAULT_TEMPLATE) ?? templates[0]
  const form = useForm<Fields>({
    resolver: zodResolver(schema),
    defaultValues: {
      template: initial?.key ?? "",
      name,
      key: keyFromName(name),
      url: "",
      dnsName: "",
      token: "",
      interval: (initial?.fields ?? emptyEndpoint).interval,
      timeout: (initial?.fields ?? emptyEndpoint).timeout,
    },
    mode: "onTouched",
  })
  const [keyFollowsName, setKeyFollowsName] = useState(true)
  const templateKey = useWatch({ control: form.control, name: "template" })
  const picked = templates.find((t) => t.key === templateKey)
  const type = picked?.fields.type ?? ""
  return (
    <CreateForm
      form={form}
      save={(f) => {
        const base = picked ? applyTemplate(emptyEndpoint, picked) : emptyEndpoint
        const own = {
          name: f.name,
          key: f.key,
          url: f.url,
          dnsName: f.dnsName,
          token: type === "push" ? f.token : "",
          interval: f.interval,
          timeout: f.timeout,
          site,
        }
        return saveEndpoint({ ...base, ...own }, { create: true, inline: true, propose })
      }}
      onSaved={(f) => onCreated({ key: f.key.trim(), label: f.name.trim(), detail: site ? `site ${site}` : undefined })}
    >
      {templates.length > 0 && (
        <div className="grid gap-2">
          <SelectField
            name="template"
            label="Template"
            options={templates.map((t) => ({ value: t.key, label: t.name, description: t.description }))}
            onValueChange={(key) => {
              const t = templates.find((t) => t.key === key)
              if (!t) return
              form.setValue("interval", t.fields.interval, { shouldValidate: form.formState.isSubmitted })
              form.setValue("timeout", t.fields.timeout, { shouldValidate: form.formState.isSubmitted })
            }}
          />
          {picked?.description && <p className="text-sm text-muted-foreground">{picked.description}</p>}
        </div>
      )}
      <TextField
        name="name"
        label="Name"
        onValueChange={(n) => {
          if (keyFollowsName) form.setValue("key", keyFromName(n), { shouldValidate: form.formState.isSubmitted })
        }}
      />
      <TextField name="key" label="Key" hint="Generated from the name." onValueChange={(k) => setKeyFollowsName(k === "")} />
      {type === "push" ? (
        propose ? (
          <TextField
            name="token"
            label="Token"
            mono
            autoComplete="off"
            hint="In the repository, write it as ${VAR}, a variable in seer's environment that holds the token."
          />
        ) : (
          <p className="text-sm text-muted-foreground">
            Seer generates the push token. It&apos;s shown on the endpoint&apos;s page.
          </p>
        )
      ) : (
        <TextField name="url" label="URL" placeholder={urlExample(type)} />
      )}
      {type === "dns" && <TextField name="dnsName" label="Name to resolve" placeholder="example.com" />}
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField
          name="interval"
          label="Interval"
          hint={type === "push" ? "How often a ping is expected." : "How often it's checked."}
        />
        {type !== "push" && <TextField name="timeout" label="Timeout" />}
      </div>
    </CreateForm>
  )
}
