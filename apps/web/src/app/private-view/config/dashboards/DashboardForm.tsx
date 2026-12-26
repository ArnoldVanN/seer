"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { ArrowDownIcon, ArrowUpIcon, PlusIcon, XIcon } from "lucide-react"
import { useState, useTransition } from "react"
import { type FieldPath, FormProvider, useFieldArray, useForm, useFormContext, useWatch } from "react-hook-form"
import { formFields, type KeyOption, ReadOnly, Section } from "@/components/config-form"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { type DashboardFields, dashboardSchema, RANGE_OPTIONS, VISIBILITY_OPTIONS } from "@/lib/dashboard-form"
import { keyFromName } from "@/lib/form-fields"
import type { TemplateOption } from "@/lib/template-form"
import { NewEndpointDialog } from "../NewEndpointDialog"
import { NewSiteDialog } from "../sites/NewSiteDialog"
import { saveDashboard } from "./actions"
import { ProposeHint, useProposesNew } from "../git-mode"

const { TextField, SelectField, CheckField, KeyListField, SiteField } = formFields<DashboardFields>()

type Props = {
  initial: DashboardFields
  // Editing an existing dashboard: its key can't change.
  existing?: boolean
  // Defined in the config file, so shown but not editable.
  readOnly?: boolean
  // An existing item from a repository. A new one is proposed when its site,
  // or else the deployment, has a repository.
  propose?: boolean
  // The repository an existing item is defined in.
  repo?: string
  // Made by config sync for a config without dashboards.
  implicit?: boolean
  // Every endpoint, from the config file and the editor.
  endpoints: KeyOption[]
  // Keys of every site.
  sites: string[]
  // Templates for endpoints created from the section pickers.
  templates: TemplateOption[]
  cancelHref: string
}

export function DashboardForm({
  initial,
  existing = false,
  readOnly = false,
  propose: proposeExisting = false,
  repo,
  implicit = false,
  endpoints,
  sites,
  templates,
  cancelHref,
}: Props) {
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
  const proposesNew = useProposesNew(site)
  const propose = existing ? proposeExisting : proposesNew

  const submit = form.handleSubmit((fields) =>
    startTransition(async () => {
      setError(undefined)
      const res = await saveDashboard(fields, { create: !existing, propose })
      if (res?.error) setError(res.error)
      for (const [name, message] of Object.entries(res?.fieldErrors ?? {})) {
        form.setError(name as FieldPath<DashboardFields>, { message }, { shouldFocus: true })
      }
    }),
  )

  return (
    <ReadOnly.Provider value={readOnly || pending}>
      <FormProvider {...form}>
        <form onSubmit={submit} noValidate className="argus-form argus-config-form grid gap-4">
          <Section title="Dashboard">
            <TextField
              name="title"
              label="Title"
              optional
              hint="Shown as the tab and page title. Empty uses the key."
              onValueChange={(title) => {
                if (keyFollowsTitle)
                  form.setValue("key", keyFromName(title), { shouldValidate: form.formState.isSubmitted })
              }}
            />
            <TextField
              name="key"
              label="Key"
              hint={existing ? "Can't change once created." : "Generated from the title. Used in the dashboard's URL."}
              readOnly={existing}
              onValueChange={(key) => setKeyFollowsTitle(key === "")}
            />
            <TextField
              name="description"
              label="Description"
              optional
              wide
              multiline
              hint="Shown above the endpoints."
            />
            <SiteField
              name="site"
              label="Site"
              sites={sites}
              hint={`The site shows it, after the dashboards the site lists.${existing ? " Can't change once created." : ""}`}
              disabled={existing}
              create={(p) => <NewSiteDialog {...p} />}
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

          <Section title="Sections">
            {implicit ? (
              <p className="text-sm text-muted-foreground sm:col-span-2">
                The config file has no dashboards, so this dashboard shows every enabled endpoint not on a site, by
                name. That includes endpoints made here.
              </p>
            ) : (
              <SectionsField endpoints={endpoints} site={site} templates={templates} />
            )}
          </Section>

          <Section title="Custom CSS" defaultOpen={initial.customCss !== ""}>
            <TextField
              name="customCss"
              label="CSS"
              optional
              wide
              multiline
              mono
              hint={`Applied to this dashboard's page, after the site's CSS. It stays loaded after navigating to another page, so scope rules with [data-dashboard="${key || "<key>"}"].`}
            />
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

// The dashboard's sections, in order. Each one picks its endpoints from those
// no other section has, since an endpoint is on a dashboard once. Endpoints
// created from a picker are on the dashboard's site.
function SectionsField({
  endpoints: given,
  site,
  templates,
}: {
  endpoints: KeyOption[]
  site: string
  templates: TemplateOption[]
}) {
  const { control } = useFormContext<DashboardFields>()
  const { fields, append, remove, move } = useFieldArray({ control, name: "sections" })
  const sections = useWatch({ control, name: "sections" })
  // Endpoints created from a picker, which the page's endpoints omit until
  // it loads again.
  const [created, setCreated] = useState<KeyOption[]>([])
  const endpoints = [...given, ...created.filter((c) => !given.some((o) => o.key === c.key))]
  return (
    <div className="grid gap-3 sm:col-span-2">
      {fields.map((f, i) => {
        const elsewhere = new Set(sections.flatMap((s, j) => (j === i ? [] : s.endpoints)))
        return (
          <div key={f.id} className="argus-dashboard-section grid gap-4 rounded-md border p-3 sm:grid-cols-2">
            <div className="flex items-center gap-1 sm:col-span-2">
              <span className="flex-1 text-sm font-medium">Section {i + 1}</span>
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                aria-label={`Move section ${i + 1} up`}
                disabled={i === 0}
                onClick={() => move(i, i - 1)}
              >
                <ArrowUpIcon />
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                aria-label={`Move section ${i + 1} down`}
                disabled={i === fields.length - 1}
                onClick={() => move(i, i + 1)}
              >
                <ArrowDownIcon />
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                aria-label={`Remove section ${i + 1}`}
                onClick={() => remove(i)}
              >
                <XIcon />
              </Button>
            </div>
            <TextField
              name={`sections.${i}.title`}
              label="Title"
              optional
              wide
              hint="Shown above the section's endpoints. Visitors can collapse a titled section."
            />
            <KeyListField
              name={`sections.${i}.endpoints`}
              label="Endpoints"
              noun="endpoint"
              options={endpoints.filter((o) => !elsewhere.has(o.key))}
              hint="Shown in this order. They may be on any site."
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
          </div>
        )
      })}
      {fields.length === 0 && (
        <p className="text-sm text-muted-foreground">No sections. The dashboard shows no endpoints.</p>
      )}
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="justify-self-start"
        onClick={() => append({ title: "", endpoints: [] })}
      >
        <PlusIcon />
        Add section
      </Button>
    </div>
  )
}
