"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { useContext, useState, useTransition } from "react"
import { FormProvider, useFieldArray, useForm, useFormContext, useWatch } from "react-hook-form"
import { formFields, ReadOnly, Section } from "@/components/config-form"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import {
  ALERT_DEFAULTS,
  type AlertFields,
  alertOptions,
  AUTO_TYPE,
  ENDPOINT_TYPES,
  type EndpointFields,
  endpointSchema,
  keyFromName,
} from "@/lib/endpoint-form"
import { NewSiteDialog } from "./sites/NewSiteDialog"
import { saveEndpoint } from "./actions"

const { TextField, SelectField, CheckField, SiteField } = formFields<EndpointFields>()

const REQUEST_TYPES = new Set([AUTO_TYPE, "http", "websocket"])
const TLS_TYPES = new Set([AUTO_TYPE, "http", "tls", "starttls", "websocket", "grpc"])
const DURATION_HINT = "e.g. 30s, 1m or 1h30m."

type Props = {
  initial: EndpointFields
  // Editing an existing endpoint: its key can't change.
  existing?: boolean
  // Defined in the config file, so shown but not editable.
  readOnly?: boolean
  // Keys of the alert targets an alert can be sent to.
  targets: string[]
  // Keys of every site.
  sites: string[]
  cancelHref: string
}

export function EndpointForm({ initial, existing = false, readOnly = false, targets, sites, cancelHref }: Props) {
  const form = useForm<EndpointFields>({
    resolver: zodResolver(endpointSchema),
    defaultValues: initial,
    mode: "onTouched",
  })
  const [pending, startTransition] = useTransition()
  const [error, setError] = useState<string>()
  // A new endpoint's key follows its name until the key is edited by hand.
  const [keyFollowsName, setKeyFollowsName] = useState(!existing)
  const type = useWatch({ control: form.control, name: "type" })
  const push = type === "push"

  const submit = form.handleSubmit((fields) =>
    startTransition(async () => {
      setError(undefined)
      const res = await saveEndpoint(fields, { create: !existing })
      if (res?.error) setError(res.error)
      for (const [name, message] of Object.entries(res?.fieldErrors ?? {})) {
        form.setError(name as keyof EndpointFields, { message }, { shouldFocus: true })
      }
    }),
  )

  return (
    <ReadOnly.Provider value={readOnly || pending}>
      <FormProvider {...form}>
        <form onSubmit={submit} noValidate className="seer-form seer-config-form grid gap-4">
          <Section title="Endpoint">
            <TextField
              name="name"
              label="Name"
              hint="Shown on dashboards."
              onValueChange={(name) => {
                if (keyFollowsName) form.setValue("key", keyFromName(name), { shouldValidate: form.formState.isSubmitted })
              }}
            />
            <TextField
              name="key"
              label="Key"
              hint={existing ? "Can't change once created." : "Generated from the name. Used in URLs and badges."}
              readOnly={existing}
              onValueChange={(key) => setKeyFollowsName(key === "")}
            />
            <SiteField
              name="site"
              label="Site"
              sites={sites}
              hint="Its alert titles and metrics name the site."
              create={(p) => <NewSiteDialog {...p} />}
            />
            <TextField name="description" label="Description" optional wide />
            <TextField
              name="links"
              label="Links"
              optional
              wide
              multiline
              placeholder="Runbook https://wiki.example.com/api"
              hint="Extra links on the endpoint's page, like a runbook. One per line: name, then URL."
            />
          </Section>

          <Section title="Check">
            <SelectField name="type" label="Type" options={ENDPOINT_TYPES} />
            {!push && <TextField name="url" label="URL" hint="e.g. https://…, tcp://host:port or icmp://host" />}
            <TextField
              name="interval"
              label="Interval"
              hint={`${push ? "How often a ping is expected" : "How often it's checked"}, ${DURATION_HINT}`}
            />
            {!push && <TextField name="timeout" label="Timeout" hint={DURATION_HINT} />}
            <CheckField name="paused" label="Paused" hint="Stops checks. Stays on dashboards as paused." />
            <CheckField name="disabled" label="Disabled" hint="Stops checks and hides it. History is kept." />
          </Section>

          {push && (
            <Section title="Push">
              <TextField
                name="token"
                label="Token"
                optional
                autoComplete="off"
                hint={existing ? "Empty keeps the current token." : "Empty generates one."}
              />
              <TextField name="grace" label="Grace" optional hint={`How late a ping may be. Empty is half the interval, at most 5m. ${DURATION_HINT}`} />
            </Section>
          )}

          {REQUEST_TYPES.has(type) && (
            <Section title="Request">
              {type !== "websocket" && <TextField name="method" label="Method" />}
              <TextField name="headers" label="Headers" optional wide multiline mono hint="One per line: Name: value" />
              <TextField
                name="body"
                label={type === "websocket" ? "Message" : "Body"}
                optional
                wide
                multiline
                mono
                hint={type === "websocket" ? "Sent once connected. The reply is [BODY]." : undefined}
              />
            </Section>
          )}

          {type === "dns" && (
            <Section title="DNS query">
              <TextField name="dnsName" label="Name" placeholder="example.com" />
              <TextField name="dnsType" label="Record type" optional placeholder="A" />
            </Section>
          )}

          {!push && (
            <Section title="Conditions">
              <TextField
                name="conditions"
                label="Conditions"
                wide
                multiline
                mono
                hint="One per line, all must hold, e.g. [STATUS] == 200 or [RESPONSE_TIME] < 500."
              />
              <TextField name="failureThreshold" label="Failure threshold" inputMode="numeric" hint="Failed checks in a row before it's down." />
              <TextField name="successThreshold" label="Success threshold" inputMode="numeric" hint="Passing checks in a row before it's up." />
              {TLS_TYPES.has(type) && <CheckField name="insecure" label="Skip TLS verification" hint="For self-signed internal services." />}
            </Section>
          )}

          {!push && (
            <Section title="Connection options" defaultOpen={hasClientOptions(initial)}>
              <TextField name="proxy" label="Proxy" optional hint="http(s) or socks5 URL. HTTP and WebSocket only." />
              <TextField name="dnsResolver" label="DNS resolver" optional hint='A nameserver, e.g. "1.1.1.1" or "tcp://1.1.1.1:53".' />
              <TextField name="tlsCertFile" label="Client certificate file" optional hint="PEM on Seer's disk, for mutual TLS." />
              <TextField name="tlsKeyFile" label="Client key file" optional />
              <TextField name="tlsCaFile" label="CA file" optional hint="Verify the server with this CA instead of the system's." />
              <TextField name="sshHostKeys" label="SSH host keys" optional wide multiline mono hint="SSH only. One per line, authorized_keys format." />
            </Section>
          )}

          <Alerts targets={targets} />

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

function hasClientOptions(f: EndpointFields) {
  return Boolean(f.proxy || f.dnsResolver || f.tlsCertFile || f.tlsKeyFile || f.tlsCaFile || f.sshHostKeys)
}

const newAlert: AlertFields = { to: "webhook", ...ALERT_DEFAULTS, sendOnResolved: true, description: "" }

function Alerts({ targets }: { targets: string[] }) {
  const { control } = useFormContext<EndpointFields>()
  const { fields, append, remove } = useFieldArray({ control, name: "alerts" })
  const readOnly = useContext(ReadOnly)
  const options = alertOptions(targets)
  return (
    <Section title="Alerts" defaultOpen={fields.length > 0}>
      <p className="text-sm text-muted-foreground sm:col-span-2">
        Providers are configured under alerting in the config file. Alert targets are managed through the admin API.
      </p>
      {fields.map((f, i) => (
        <div key={f.id} className="grid gap-4 rounded-lg border p-4 sm:col-span-2 sm:grid-cols-2">
          <SelectField name={`alerts.${i}.to`} label="Send to" options={options} />
          <TextField name={`alerts.${i}.description`} label="Description" optional />
          <TextField name={`alerts.${i}.failureThreshold`} label="Failure threshold" inputMode="numeric" hint="Failed checks in a row before it alerts." />
          <TextField name={`alerts.${i}.successThreshold`} label="Success threshold" inputMode="numeric" hint="Passing checks in a row before it resolves." />
          <CheckField name={`alerts.${i}.sendOnResolved`} label="Send on resolve" />
          <div className="flex items-end justify-end">
            <Button type="button" variant="outline" size="sm" disabled={readOnly} onClick={() => remove(i)}>
              Remove alert
            </Button>
          </div>
        </div>
      ))}
      <div className="sm:col-span-2">
        <Button type="button" variant="outline" size="sm" disabled={readOnly} onClick={() => append(newAlert)}>
          Add alert
        </Button>
      </div>
    </Section>
  )
}
