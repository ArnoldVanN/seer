"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { useState, useTransition } from "react"
import { FormProvider, useForm, useWatch } from "react-hook-form"
import { formFields, ReadOnly, Section } from "@/components/config-form"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { type DashboardFields, dashboardSchema, RANGE_OPTIONS, VISIBILITY_OPTIONS } from "@/lib/dashboard-form"
import { keyFromName } from "@/lib/form-fields"
import { saveDashboard } from "./actions"

const { TextField, SelectField, CheckField } = formFields<DashboardFields>()

type Props = {
  initial: DashboardFields
  // Editing an existing dashboard: its key can't change.
  existing?: boolean
  // Defined in the config file, so shown but not editable.
  readOnly?: boolean
  // Endpoint groups per site key, for the groups hint. The top level is "".
  groupsBySite: Record<string, string[]>
  cancelHref: string
}

export function DashboardForm({ initial, existing = false, readOnly = false, groupsBySite, cancelHref }: Props) {
  const form = useForm<DashboardFields>({
    resolver: zodResolver(dashboardSchema),
    defaultValues: initial,
    mode: "onTouched",
  })
  const [pending, startTransition] = useTransition()
  const [error, setError] = useState<string>()
  // A new dashboard's key follows its title until the key is edited by hand.
  const [keyFollowsTitle, setKeyFollowsTitle] = useState(!existing)
  const [key, site, visibility] = useWatch({ control: form.control, name: ["key", "site", "visibility"] })
  const groups = groupsBySite[site.trim()] ?? []

  const submit = form.handleSubmit((fields) =>
    startTransition(async () => {
      setError(undefined)
      const res = await saveDashboard(fields, { create: !existing })
      if (res?.error) setError(res.error)
      for (const [name, message] of Object.entries(res?.fieldErrors ?? {})) {
        form.setError(name as keyof DashboardFields, { message }, { shouldFocus: true })
      }
    }),
  )

  return (
    <ReadOnly.Provider value={readOnly || pending}>
      <FormProvider {...form}>
        <form onSubmit={submit} noValidate className="seer-form seer-config-form grid gap-4">
          <Section title="Dashboard">
            <TextField
              name="title"
              label="Title"
              optional
              hint="Shown as the tab and page title. Empty uses the key."
              onValueChange={(title) => {
                if (keyFollowsTitle) form.setValue("key", keyFromName(title), { shouldValidate: form.formState.isSubmitted })
              }}
            />
            <TextField
              name="key"
              label="Key"
              hint={existing ? "Can't change once created." : "Generated from the title. Used in the dashboard's URL."}
              readOnly={existing}
              onValueChange={(key) => setKeyFollowsTitle(key === "")}
            />
            <TextField name="description" label="Description" optional wide multiline hint="Shown above the endpoints." />
            <TextField
              name="site"
              label="Site"
              optional
              hint="Key of the site it belongs to. Its groups only match that site's endpoints. Leave empty if you don't use sites."
            />
            <SelectField name="defaultRange" label="Default history range" options={RANGE_OPTIONS} />
            <SelectField name="visibility" label="Visibility" options={VISIBILITY_OPTIONS} />
            {visibility === "private" && (
              <TextField
                name="allowedGroups"
                label="Allowed groups"
                optional
                multiline
                hint="Identity provider groups that may view it, one per line. Empty allows every signed-in user."
              />
            )}
            <CheckField
              name="unlisted"
              label="Unlisted"
              hint="No tab and never the home page. Its page and its endpoints' badges still work."
            />
          </Section>

          <Section title="Endpoints">
            <TextField
              name="groups"
              label="Groups"
              optional
              multiline
              hint={
                groups.length
                  ? `Endpoint groups shown, in order, one per line. On this site: ${groups.join(", ")}.`
                  : "Endpoint groups shown, in order, one per line. No endpoints on this site have a group yet."
              }
            />
            <TextField
              name="endpointKeys"
              label="Endpoints"
              optional
              multiline
              mono
              hint="Endpoint keys shown after the groups, one per line. They may be on any site."
            />
          </Section>

          <Section title="Custom CSS" defaultOpen={initial.customCss !== ""}>
            <TextField name="customCss" label="CSS" optional wide multiline mono hint={`Applied to this dashboard's page, after the site's CSS. It stays loaded after navigating to another page, so scope rules with [data-dashboard="${key || "<key>"}"].`}
            />
          </Section>

          {error && (
            <Alert variant="destructive">
              <AlertDescription className="whitespace-pre-line">{error}</AlertDescription>
            </Alert>
          )}
          {!readOnly && (
            <div className="flex gap-3">
              <Button type="submit" className="seer-button" disabled={pending}>
                {pending ? "Saving…" : "Save"}
              </Button>
              <Button asChild variant="outline">
                <a href={cancelHref}>Cancel</a>
              </Button>
            </div>
          )}
        </form>
      </FormProvider>
    </ReadOnly.Provider>
  )
}
