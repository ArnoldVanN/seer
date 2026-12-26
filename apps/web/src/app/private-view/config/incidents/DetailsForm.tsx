"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { useState, useTransition } from "react"
import { type FieldPath, FormProvider, useForm, useWatch } from "react-hook-form"
import { formFields, type KeyOption, ReadOnly, Section } from "@/components/config-form"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { type DetailsFields, detailsSchema } from "@/lib/incident-form"
import { editIncident } from "./actions"
import { useBrowserZone, zoneHint } from "./fields"

const { TextField, KeyListField } = formFields<DetailsFields>()

export function DetailsForm({
  id,
  initial,
  endpoints,
}: {
  id: string
  initial: DetailsFields
  endpoints: KeyOption[]
}) {
  const form = useForm<DetailsFields>({
    resolver: zodResolver(detailsSchema),
    defaultValues: initial,
    mode: "onTouched",
  })
  const [pending, startTransition] = useTransition()
  const [error, setError] = useState<string>()
  const [saved, setSaved] = useState(false)
  const timezone = useWatch({ control: form.control, name: "timezone" })
  useBrowserZone(form, ["start", "end"])

  const submit = form.handleSubmit((fields) =>
    startTransition(async () => {
      setError(undefined)
      setSaved(false)
      const res = await editIncident(id, {
        ...fields,
        start: fields.start !== form.formState.defaultValues?.start ? fields.start : "",
      })
      if (res.error) setError(res.error)
      for (const [name, message] of Object.entries(res.fieldErrors ?? {})) {
        form.setError(name as FieldPath<DetailsFields>, { message }, { shouldFocus: true })
      }
      if (res.saved) {
        form.reset(fields)
        setSaved(true)
      }
    }),
  )

  return (
    <ReadOnly.Provider value={pending}>
      <FormProvider {...form}>
        <form onSubmit={submit} noValidate className="argus-form argus-config-form grid gap-4">
          <Section title="Details" defaultOpen={false}>
            <TextField name="title" label="Title" wide />
            <KeyListField
              name="endpoints"
              label="Affected endpoints"
              noun="endpoint"
              options={endpoints}
              hint="Without endpoints it's shown on every dashboard of the site."
            />
            <TextField name="start" label="Started" type="datetime-local" hint={zoneHint(timezone)} />
            {initial.kind === "announcement" && (
              <TextField
                name="end"
                label="Ends"
                type="datetime-local"
                optional
                hint="Empty shows it until it's ended by hand."
              />
            )}
            <div className="flex items-center gap-3 sm:col-span-2">
              <Button type="submit" className="argus-button" disabled={pending}>
                {pending ? "Saving…" : "Save details"}
              </Button>
              {saved && !form.formState.isDirty && <span className="text-sm text-muted-foreground">Saved.</span>}
            </div>
          </Section>
          {error && (
            <Alert variant="destructive">
              <AlertDescription className="whitespace-pre-line">{error}</AlertDescription>
            </Alert>
          )}
        </form>
      </FormProvider>
    </ReadOnly.Provider>
  )
}
