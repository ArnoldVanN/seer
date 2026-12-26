"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { useMemo, useState, useTransition } from "react"
import { FormProvider, useForm, useWatch } from "react-hook-form"
import { formFields, type KeyOption, ReadOnly, Section } from "@/components/config-form"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { POWERED_BY_OPTIONS, type SiteFields, siteSchemaFor } from "@/lib/site-form"
import { NewDashboardDialog } from "../dashboards/NewDashboardDialog"
import { saveSite } from "./actions"
import { ProposeHint, useProposesNew } from "../git-mode"

const { TextField, SelectField, CheckField, KeyListField } = formFields<SiteFields>()

type Props = {
  initial: SiteFields
  // Editing an existing site: its key can't change.
  existing?: boolean
  // Defined in the config file, so shown but not editable.
  readOnly?: boolean
  // An existing site from the deployment's repository. A new one is proposed
  // when the deployment has a repository.
  propose?: boolean
  // Every dashboard, from the config file and the editor.
  dashboards: KeyOption[]
  // Hosts of the other sites, to their site keys.
  takenHosts: Record<string, string>
  // The site serves the host this editor is open on.
  servesThisHost?: boolean
  cancelHref: string
}

export function SiteForm({
  initial,
  existing = false,
  readOnly = false,
  propose: proposeExisting = false,
  dashboards: given,
  takenHosts,
  servesThisHost = false,
  cancelHref,
}: Props) {
  const schema = useMemo(() => siteSchemaFor(takenHosts), [takenHosts])
  const form = useForm<SiteFields>({
    resolver: zodResolver(schema),
    defaultValues: initial,
    mode: "onTouched",
  })
  const [pending, startTransition] = useTransition()
  const [error, setError] = useState<string>()
  const [key, allDashboards, isPrivate, publicOnly, emailSubscribers] = useWatch({
    control: form.control,
    name: ["key", "allDashboards", "private", "publicOnly", "emailSubscribers"],
  })
  const proposesNew = useProposesNew()
  const propose = existing ? proposeExisting : proposesNew
  // Dashboards created from the picker, which the page's dashboards omit
  // until it loads again.
  const [created, setCreated] = useState<KeyOption[]>([])
  const dashboards = [...given, ...created.filter((c) => !given.some((o) => o.key === c.key))]

  const submit = form.handleSubmit((fields) =>
    startTransition(async () => {
      setError(undefined)
      const res = await saveSite(fields, { create: !existing, propose })
      if (res?.error) setError(res.error)
      for (const [name, message] of Object.entries(res?.fieldErrors ?? {})) {
        form.setError(name as keyof SiteFields, { message }, { shouldFocus: true })
      }
    }),
  )

  return (
    <ReadOnly.Provider value={readOnly || pending}>
      <FormProvider {...form}>
        <form onSubmit={submit} noValidate className="argus-form argus-config-form grid gap-4">
          <Section title="Site">
            <TextField
              name="key"
              label="Key"
              hint={
                existing
                  ? "Can't change once created."
                  : "Dashboards and endpoints with this key as their site belong to it. Its dashboards are shown here."
              }
              readOnly={existing}
            />
            <TextField
              name="hosts"
              label="Hosts"
              multiline
              mono
              hint="Hostnames the site answers on, one per line, such as status.example.com. A hostname can only be on one site."
            />
            <CheckField
              name="private"
              label="Private"
              hint="Everything on the site needs sign-in, public dashboards included. Its public pages stay open without sign-in for up to a minute after enabling it."
            />
            {isPrivate && (
              <TextField
                name="allowedGroups"
                label="Allowed groups"
                optional
                multiline
                hint="Identity provider groups that may use the site, one per line. Empty allows every signed-in user."
              />
            )}
            {!isPrivate && (
              <CheckField
                name="publicOnly"
                label="Public only"
                hint="The site's hosts serve only its public pages, without private dashboards, sign-in, this editor or user management. Use another site's host to edit it. The admin API still serves its private dashboards."
              />
            )}
            {!isPrivate && publicOnly && servesThisHost && !readOnly && (
              <Alert variant="destructive">
                <AlertDescription>
                  This editor is open on a host of this site. After saving, the host returns 404 for the editor and
                  sign-in. Edit the site from a host of another site instead.
                </AlertDescription>
              </Alert>
            )}
            {!isPrivate && (
              <CheckField
                name="emailSubscribers"
                label="Email subscribers"
                hint="Visitors subscribe to the site's incident updates by email on its Subscribe page. Needs smtp in the config file."
              />
            )}
            {!isPrivate && emailSubscribers && (
              <TextField
                name="maxSubscribers"
                label="Most subscribers"
                inputMode="numeric"
                hint="At this many confirmed subscribers, the Subscribe page refuses new addresses. Empty is no limit."
              />
            )}
          </Section>

          <Section title="Dashboards">
            <CheckField
              name="allDashboards"
              label="Every dashboard"
              hint="Lists every dashboard, including those created later, from the config file or the editor."
            />
            {!allDashboards && (
              <KeyListField
                name="dashboards"
                label="Dashboards"
                noun="dashboard"
                options={dashboards}
                hint="Dashboards that belong to this site are always shown. List them to set the tab order, or add dashboards from elsewhere."
                create={(p) => (
                  // A new site's key can still change, so its new dashboards
                  // stay on the top level.
                  <NewDashboardDialog
                    {...p}
                    site={existing ? key : ""}
                    onCreated={(o) => {
                      setCreated((c) => [...c, o])
                      p.onCreated(o)
                    }}
                  />
                )}
              />
            )}
          </Section>

          <Section title="Branding" defaultOpen={hasBranding(initial)}>
            <p className="text-sm text-muted-foreground sm:col-span-2">
              Each field overrides the config file&apos;s top-level ui. Empty fields use it.
            </p>
            <TextField name="title" label="Title" optional hint="Page title." />
            <TextField name="description" label="Description" optional hint="Meta description." />
            <TextField name="logoUrl" label="Logo URL" optional hint="Header logo. none hides it." />
            <TextField name="logoDarkUrl" label="Dark mode logo URL" optional />
            <TextField
              name="homeUrl"
              label="Home URL"
              optional
              hint="Where the logo links to, such as your main site."
            />
            <TextField name="faviconUrl" label="Favicon URL" optional />
            <TextField name="footer" label="Footer" optional wide multiline hint="Footer text. Line breaks are kept." />
            <TextField
              name="footerLinks"
              label="Footer links"
              optional
              wide
              multiline
              hint="One per line: the name, then the URL. Replaces the top-level footer links when set."
            />
            <SelectField name="poweredBy" label='"Powered by Argus" credit' options={POWERED_BY_OPTIONS} />
          </Section>

          <Section title="Custom CSS" defaultOpen={initial.customCss !== ""}>
            <TextField
              name="customCss"
              label="CSS"
              optional
              wide
              multiline
              mono
              hint={`Added after the top-level CSS on every page of ${key || "the site"}.`}
            />
          </Section>

          <Section title="Repository" defaultOpen={initial.repo !== ""}>
            <p className="text-sm text-muted-foreground sm:col-span-2">
              Argus pulls the site&apos;s dashboards, endpoints, maintenance windows and alert targets from a file in
              this repository, and the editor proposes changes to them as a pull request. The file holds only the
              site&apos;s items, without their site. A site without a repository leaves the Repository field empty.
            </p>
            <TextField name="repo" label="Repository" optional mono hint="owner/name, such as acme/status." />
            <TextField name="repoPath" label="File" mono hint="Relative to the repository root, such as argus.yaml." />
            <TextField
              name="repoBranch"
              label="Branch"
              optional
              mono
              placeholder="main"
              hint="The branch argus pulls from, and that pull requests merge into."
            />
            <TextField
              name="repoPrBranch"
              label="Pull request branch"
              optional
              mono
              placeholder={`argus/${key || "<site>"}`}
            />
            <TextField
              name="repoApiUrl"
              label="API URL"
              optional
              mono
              placeholder="https://api.github.com"
              hint="For GitHub Enterprise or another GitHub-compatible host."
            />
            <TextField
              name="repoToken"
              label="Token"
              optional
              mono
              hint={`Needs read and write access to the repository's contents and pull requests. ${
                propose
                  ? "Argus stores a pasted token as one of the deployment's secrets, and the repository gets a ${secret:NAME} reference to it."
                  : "Argus stores a pasted token as one of the site's secrets."
              } Empty keeps the saved token.`}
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
              {propose && <ProposeHint />}
            </div>
          )}
        </form>
      </FormProvider>
    </ReadOnly.Provider>
  )
}

function hasBranding(f: SiteFields): boolean {
  return (
    [f.title, f.description, f.logoUrl, f.logoDarkUrl, f.homeUrl, f.faviconUrl, f.footer, f.footerLinks].some(
      Boolean,
    ) || f.poweredBy !== "inherit"
  )
}
