"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { useState, useTransition } from "react"
import { type FieldPath, FormProvider, useForm, useWatch } from "react-hook-form"
import { formFields, type KeyOption, type Option, ReadOnly, Section } from "@/components/config-form"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { type NewIncidentFields, newIncidentSchema } from "@/lib/incident-form"
import { createIncident } from "./actions"
import { INCIDENT_STATUS_OPTIONS, KIND_OPTIONS, useBrowserZone, zoneHint } from "./fields"

const { TextField, SelectField, KeyListField, CheckField } = formFields<NewIncidentFields>()

export function NewIncidentForm({
  initial,
  sites,
  endpoints,
  cancelHref,
}: {
  initial: NewIncidentFields
  sites: Option[]
  endpoints: KeyOption[]
  cancelHref: string
}) {
  const form = useForm<NewIncidentFields>({
    resolver: zodResolver(newIncidentSchema),
    defaultValues: initial,
    mode: "onTouched",
  })
  const [pending, startTransition] = useTransition()
  const [error, setError] = useState<string>()
  const [kind, timezone] = useWatch({ control: form.control, name: ["kind", "timezone"] })
  useBrowserZone(form, ["start", "end"])

  const submit = form.handleSubmit((fields) =>
    startTransition(async () => {
      setError(undefined)
      const res = await createIncident(fields)
      if (res?.error) setError(res.error)
      for (const [name, message] of Object.entries(res?.fieldErrors ?? {})) {
        form.setError(name as FieldPath<NewIncidentFields>, { message }, { shouldFocus: true })
      }
    }),
  )

  return (
    <ReadOnly.Provider value={pending}>
      <FormProvider {...form}>
        <form onSubmit={submit} noValidate className="argus-form argus-config-form grid gap-4">
          <Section title={kind === "announcement" ? "Announcement" : "Incident"}>
            <SelectField name="kind" label="Type" options={KIND_OPTIONS} />
            {sites.length > 1 && <SelectField name="site" label="Site" options={sites} />}
            <TextField name="title" label="Title" wide hint="Shown in the banner and the site's incident history." />
            {kind === "incident" && <SelectField name="status" label="Status" options={INCIDENT_STATUS_OPTIONS} />}
            <TextField
              name="message"
              label={kind === "incident" ? "First update" : "Message"}
              wide
              multiline
              hint="Plain text. Line breaks are kept."
            />
            <KeyListField
              name="endpoints"
              label="Affected endpoints"
              noun="endpoint"
              options={endpoints}
              hint="Dashboards that show any of them show the banner and mark them. Without endpoints it's shown on every dashboard of the site."
            />
            <CheckField
              name="notify"
              label="Email subscribers"
              hint={
                kind === "announcement"
                  ? "Emails it to the site's subscribers when it starts, if the site takes them and its public page shows it."
                  : "Emails it to the site's subscribers, if the site takes them and its public page shows the incident."
              }
            />
          </Section>
          <Section title="Times" defaultOpen={false}>
            <TextField
              name="start"
              label="Started"
              type="datetime-local"
              optional
              hint={`Empty is now. ${zoneHint(timezone)}${kind === "announcement" ? " A later time schedules the announcement." : ""}`}
            />
            {kind === "announcement" && (
              <TextField
                name="end"
                label="Ends"
                type="datetime-local"
                optional
                hint="Empty shows it until it's ended by hand."
              />
            )}
          </Section>
          {error && (
            <Alert variant="destructive">
              <AlertDescription className="whitespace-pre-line">{error}</AlertDescription>
            </Alert>
          )}
          <div className="flex gap-3">
            <Button type="submit" className="argus-button" disabled={pending}>
              {pending ? "Posting…" : kind === "announcement" ? "Post announcement" : "Post incident"}
            </Button>
            <Button asChild variant="outline">
              <a href={cancelHref}>Cancel</a>
            </Button>
          </div>
        </form>
      </FormProvider>
    </ReadOnly.Provider>
  )
}
