"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { useContext, useEffect, useId, useState, useTransition } from "react"
import { Controller, type FieldPath, FormProvider, useForm, useFormContext, useWatch } from "react-hook-form"
import { formFields, type KeyOption, type Option, ReadOnly, Section } from "@/components/config-form"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Field, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { keyFromName } from "@/lib/form-fields"
import { inZone, type MaintenanceFields, maintenanceSchema, WEEKDAYS } from "@/lib/maintenance-form"
import type { TemplateOption } from "@/lib/template-form"
import { NewEndpointDialog } from "../NewEndpointDialog"
import { NewSiteDialog } from "../sites/NewSiteDialog"
import { saveWindow } from "./actions"
import { ProposeHint, useProposesNew } from "../git-mode"

const { TextField, SelectField, KeyListField, SiteField } = formFields<MaintenanceFields>()

const SCHEDULE_OPTIONS: Option[] = [
  { value: "once", label: "Once", description: "From a start to an optional end" },
  { value: "weekly", label: "Weekly", description: "On some days of the week, at the same time" },
]

type Props = {
  initial: MaintenanceFields
  // Editing an existing window: its key can't change.
  existing?: boolean
  // Defined in the config file, so shown but not editable.
  readOnly?: boolean
  // An existing item from a repository. A new one is proposed when its site,
  // or else the deployment, has a repository.
  propose?: boolean
  // The repository an existing item is defined in.
  repo?: string
  // Every endpoint, from the config file and the editor.
  endpoints: KeyOption[]
  // Keys of every site.
  sites: string[]
  // Templates for endpoints created from the endpoint picker.
  templates: TemplateOption[]
  cancelHref: string
}

export function MaintenanceForm({
  initial,
  existing = false,
  readOnly = false,
  propose: proposeExisting = false,
  repo,
  endpoints: given,
  sites,
  templates,
  cancelHref,
}: Props) {
  const form = useForm<MaintenanceFields>({
    resolver: zodResolver(maintenanceSchema),
    defaultValues: initial,
    mode: "onTouched",
  })
  const [pending, startTransition] = useTransition()
  const [error, setError] = useState<string>()
  // A new window's key follows its title until the key is edited by hand.
  const [keyFollowsTitle, setKeyFollowsTitle] = useState(!existing)
  const [site, schedule, timezone] = useWatch({ control: form.control, name: ["site", "schedule", "timezone"] })
  const proposesNew = useProposesNew(site)
  const propose = existing ? proposeExisting : proposesNew
  // Endpoints created from the picker, which the page's endpoints omit until
  // it loads again.
  const [created, setCreated] = useState<KeyOption[]>([])
  const endpoints = [...given, ...created.filter((c) => !given.some((o) => o.key === c.key))]

  // The server renders a one-off window's times in UTC. Once mounted, they
  // move to the browser's timezone, naming the same instants.
  useEffect(() => {
    const browser = Intl.DateTimeFormat().resolvedOptions().timeZone
    if (browser && !form.formState.isDirty) form.reset(inZone(form.getValues(), browser))
  }, [form])

  const submit = form.handleSubmit((fields) =>
    startTransition(async () => {
      setError(undefined)
      const res = await saveWindow(fields, { create: !existing, propose })
      if (res?.error) setError(res.error)
      for (const [name, message] of Object.entries(res?.fieldErrors ?? {})) {
        form.setError(name as FieldPath<MaintenanceFields>, { message }, { shouldFocus: true })
      }
    }),
  )

  return (
    <ReadOnly.Provider value={readOnly || pending}>
      <FormProvider {...form}>
        <form onSubmit={submit} noValidate className="argus-form argus-config-form grid gap-4">
          <Section title="Window">
            <TextField
              name="title"
              label="Title"
              optional
              hint="Shown on dashboards that include a covered endpoint."
              onValueChange={(title) => {
                if (keyFollowsTitle)
                  form.setValue("key", keyFromName(title), { shouldValidate: form.formState.isSubmitted })
              }}
            />
            <TextField
              name="key"
              label="Key"
              hint={existing ? "Can't change once created." : "Generated from the title."}
              readOnly={existing}
              onValueChange={(k) => setKeyFollowsTitle(k === "")}
            />
            <TextField name="description" label="Description" optional wide multiline hint="Shown below the title." />
            <SiteField
              name="site"
              label="Site"
              sites={sites}
              hint={`Groups the window with a site. It covers its endpoints on every dashboard that shows them.${existing ? " Can't change once created." : ""}`}
              disabled={existing}
              create={(p) => <NewSiteDialog {...p} />}
            />
            <KeyListField
              name="endpoints"
              label="Endpoints"
              noun="endpoint"
              options={endpoints}
              hint="Their checks keep running, but results inside the window don't count toward uptime, don't change status and don't alert."
              create={(p) => (
                <NewEndpointDialog
                  {...p}
                  site={site}
                  templates={templates}
                  onCreated={(o) => {
                    setCreated((c) => [...c, o])
                    p.onCreated(o)
                  }}
                />
              )}
            />
          </Section>

          <Section title="Schedule">
            <SelectField name="schedule" label="Repeats" options={SCHEDULE_OPTIONS} />
            <TextField
              name="timezone"
              label="Timezone"
              mono
              hint={
                schedule === "once"
                  ? "IANA name, such as Europe/Amsterdam. Start and end are in this timezone."
                  : "IANA name, such as Europe/Amsterdam. The start time is in this timezone, and follows its daylight saving changes."
              }
            />
            {schedule === "once" ? (
              <>
                <TextField name="start" label="Start" type="datetime-local" />
                <TextField
                  name="end"
                  label="End"
                  type="datetime-local"
                  optional
                  hint="Empty keeps the window open until it's given an end or deleted, such as for an outage whose end isn't known yet."
                />
              </>
            ) : (
              <>
                <DaysField />
                <TextField
                  name="time"
                  label="Start time"
                  type="time"
                  hint={`In ${timezone || "the timezone above"}.`}
                />
                <TextField name="duration" label="Duration" mono hint="Such as 30m or 2h, up to 168h." />
              </>
            )}
          </Section>

          {error && (
            <Alert variant="destructive">
              <AlertDescription className="whitespace-pre-line">{error}</AlertDescription>
            </Alert>
          )}
          {!readOnly && (
            <div className="flex gap-3">
              <Button type="submit" className="argus-button" disabled={pending}>
                {pending ? (propose ? "Proposing…" : "Saving…") : propose ? "Propose change" : "Save"}
              </Button>
              <Button asChild variant="outline">
                <a href={cancelHref}>Cancel</a>
              </Button>
              {propose && <ProposeHint site={site} repo={existing ? repo : undefined} />}
            </div>
          )}
        </form>
      </FormProvider>
    </ReadOnly.Provider>
  )
}

function DaysField() {
  const { control } = useFormContext<MaintenanceFields>()
  const readOnly = useContext(ReadOnly)
  const id = useId()
  return (
    <Controller
      control={control}
      name="days"
      render={({ field, fieldState }) => (
        <Field data-invalid={fieldState.invalid} className="sm:col-span-2">
          <FieldLabel id={id}>Days</FieldLabel>
          <ToggleGroup
            type="multiple"
            variant="outline"
            size="sm"
            aria-labelledby={id}
            disabled={readOnly}
            value={field.value}
            onValueChange={field.onChange}
            className="flex-wrap"
          >
            {WEEKDAYS.map((d) => (
              <ToggleGroupItem key={d.value} value={d.value}>
                {d.label}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
          <FieldDescription>None picked means every day.</FieldDescription>
          <FieldError errors={[fieldState.error]} />
        </Field>
      )}
    />
  )
}
