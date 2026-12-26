"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { useState, useTransition } from "react"
import { FormProvider, useForm, useWatch } from "react-hook-form"
import { formFields, ReadOnly } from "@/components/config-form"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { type UpdateFields, updateSchema } from "@/lib/incident-form"
import type { IncidentView } from "@/lib/types"
import { editUpdate, postUpdate } from "./actions"
import { ANNOUNCEMENT_STATUS_OPTIONS, INCIDENT_STATUS_OPTIONS, useBrowserZone, zoneHint } from "./fields"

const { TextField, SelectField, CheckField } = formFields<UpdateFields>()

// Posts a new update to the incident, or edits the update with id.
export function UpdateForm({
  kind,
  incidentId,
  id,
  initial,
  onDone,
}: {
  kind: IncidentView["kind"]
  incidentId: string
  id?: string
  initial: UpdateFields
  onDone?: () => void
}) {
  const form = useForm<UpdateFields>({ resolver: zodResolver(updateSchema), defaultValues: initial, mode: "onTouched" })
  const [pending, startTransition] = useTransition()
  const [error, setError] = useState<string>()
  const timezone = useWatch({ control: form.control, name: "timezone" })
  useBrowserZone(form, ["postedAt"])

  const submit = form.handleSubmit((fields) =>
    startTransition(async () => {
      setError(undefined)
      // An edited update keeps its time unless it was changed, since the
      // field cuts it to the minute, and a scheduled announcement's may be
      // in the future.
      const res = id
        ? await editUpdate(id, {
            ...fields,
            postedAt: fields.postedAt !== form.formState.defaultValues?.postedAt ? fields.postedAt : "",
          })
        : await postUpdate(incidentId, fields)
      if (res.error) return setError(res.error)
      if (!id) form.reset({ ...fields, message: "", postedAt: "", notify: true })
      onDone?.()
    }),
  )

  return (
    <ReadOnly.Provider value={pending}>
      <FormProvider {...form}>
        <form onSubmit={submit} noValidate className="argus-form argus-update-form grid gap-4 sm:grid-cols-2">
          <SelectField
            name="status"
            label="Status"
            options={kind === "incident" ? INCIDENT_STATUS_OPTIONS : ANNOUNCEMENT_STATUS_OPTIONS}
          />
          <TextField
            name="postedAt"
            label="Posted"
            type="datetime-local"
            optional
            hint={id ? `Empty keeps its time. ${zoneHint(timezone)}` : `Empty is now. ${zoneHint(timezone)}`}
          />
          <TextField name="message" label="Message" wide multiline />
          {!id && (
            <CheckField
              name="notify"
              label="Email subscribers"
              hint="Emails the update to the site's subscribers, if the site takes them and its public page shows the incident."
            />
          )}
          {error && (
            <Alert variant="destructive" className="sm:col-span-2">
              <AlertDescription className="whitespace-pre-line">{error}</AlertDescription>
            </Alert>
          )}
          <div className="flex gap-3 sm:col-span-2">
            <Button type="submit" className="argus-button" disabled={pending}>
              {pending ? (id ? "Saving…" : "Posting…") : id ? "Save update" : "Post update"}
            </Button>
            {onDone && id && (
              <Button type="button" variant="outline" onClick={onDone}>
                Cancel
              </Button>
            )}
          </div>
        </form>
      </FormProvider>
    </ReadOnly.Provider>
  )
}
