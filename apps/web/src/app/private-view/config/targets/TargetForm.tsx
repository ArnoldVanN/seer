"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { useState, useTransition } from "react"
import { type FieldPath, FormProvider, useForm, useWatch } from "react-hook-form"
import { formFields, ReadOnly, Section } from "@/components/config-form"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { secretHint } from "@/lib/form-fields"
import { TARGET_TYPES, type TargetFields, targetSchema } from "@/lib/target-form"
import { NewSiteDialog } from "../sites/NewSiteDialog"
import { saveTarget } from "./actions"
import { ProposeHint, useProposesNew } from "../git-mode"

const { TextField, SelectField, SiteField } = formFields<TargetFields>()

const URL_HINTS: Record<string, string> = {
  webhook: "Receives each alert as a JSON POST, or with the method below.",
  slack: "The incoming webhook URL from the Slack app's settings.",
  discord: "The webhook URL from the Discord channel's integrations.",
}

type Props = {
  initial: TargetFields
  // Editing an existing target: its key can't change.
  existing?: boolean
  // Defined in the config file, so shown but not editable.
  readOnly?: boolean
  // An existing item from a repository. A new one is proposed when its site,
  // or else the deployment, has a repository.
  propose?: boolean
  // The repository an existing item is defined in.
  repo?: string
  // Argus has a secrets store.
  secrets?: boolean
  // Keys of every site.
  sites: string[]
  // The host of the stored target's URL, which the API returns in place of
  // the URL.
  urlHost?: string
  cancelHref: string
}

export function TargetForm({
  initial,
  existing = false,
  readOnly = false,
  propose: proposeExisting = false,
  repo,
  secrets = false,
  sites,
  urlHost,
  cancelHref,
}: Props) {
  const form = useForm<TargetFields>({
    resolver: zodResolver(targetSchema),
    defaultValues: initial,
    mode: "onTouched",
  })
  const [pending, startTransition] = useTransition()
  const [error, setError] = useState<string>()
  const [type, site] = useWatch({ control: form.control, name: ["type", "site"] })
  const proposesNew = useProposesNew(site)
  const propose = existing ? proposeExisting : proposesNew
  const kept = initial.storedType === type

  const submit = form.handleSubmit((fields) =>
    startTransition(async () => {
      setError(undefined)
      const res = await saveTarget(fields, { create: !existing, propose })
      if (res?.error) setError(res.error)
      for (const [name, message] of Object.entries(res?.fieldErrors ?? {})) {
        form.setError(name as FieldPath<TargetFields>, { message }, { shouldFocus: true })
      }
    }),
  )

  return (
    <ReadOnly.Provider value={readOnly || pending}>
      <FormProvider {...form}>
        <form onSubmit={submit} noValidate className="argus-form argus-config-form grid gap-4">
          <Section title="Target">
            <TextField
              name="key"
              label="Key"
              hint={existing ? "Can't change once created." : "Endpoint alerts name the target by this key."}
              readOnly={existing}
            />
            <SiteField
              name="site"
              label="Site"
              sites={sites}
              hint={`Only this site's endpoints can send alerts to the target. Without a site, every endpoint can.${existing ? " Can't change once created." : ""}`}
              disabled={existing}
              create={(p) => <NewSiteDialog {...p} />}
            />
            <SelectField name="type" label="Type" options={TARGET_TYPES} />
            {type === "email" ? (
              <TextField
                name="to"
                label="Recipients"
                wide
                multiline
                hint="Email addresses, one per line. Sent through the server under smtp in the config file."
              />
            ) : (
              <>
                <TextField
                  name="url"
                  label="Webhook URL"
                  wide
                  mono
                  autoComplete="off"
                  optional={kept}
                  placeholder={kept && urlHost ? `https://${urlHost}/…` : undefined}
                  hint={
                    readOnly
                      ? `${URL_HINTS[type]} The URL is hidden.`
                      : [
                          URL_HINTS[type],
                          kept && !initial.url && "The stored URL is hidden. Leave it empty to keep it.",
                          secretHint("URL", secrets, propose),
                        ]
                          .filter(Boolean)
                          .join(" ")
                  }
                />
                {type === "webhook" && (
                  <>
                    <TextField name="method" label="Method" optional placeholder="POST" />
                    <TextField
                      name="headers"
                      label="Headers"
                      optional
                      wide
                      multiline
                      mono
                      hint={[
                        kept
                          ? "One per line, as Name: value. Stored values are hidden. A header without a value keeps its stored value."
                          : "One per line, as Name: value. Use them for the receiver's credentials.",
                        secretHint("value", secrets, propose),
                      ]
                        .filter(Boolean)
                        .join(" ")}
                    />
                  </>
                )}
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
