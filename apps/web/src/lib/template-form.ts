import { create } from "@bufbuild/protobuf"
import { type CheckTemplate, CheckTemplateSchema } from "@argus/protos/check-templates"
import { emptyEndpoint, type EndpointFields, endpointToFields, fieldsToEndpoint } from "./endpoint-form"

// A check template as the forms use it. fields holds its settings, with the
// template's key, name and description in the fields of the same name.
export type TemplateOption = { key: string; name: string; description: string; fields: EndpointFields }

// The fields each endpoint sets itself, which a template omits.
type OwnFields = Pick<
  EndpointFields,
  "key" | "name" | "site" | "description" | "links" | "url" | "dnsName" | "token" | "paused" | "disabled"
>

const noOwnFields: OwnFields = {
  key: "",
  name: "",
  site: "",
  description: "",
  links: "",
  url: "",
  dnsName: "",
  token: "",
  paused: false,
  disabled: false,
}

export const emptyTemplate: EndpointFields = { ...emptyEndpoint, type: "http" }

export function templateOption(t: CheckTemplate): TemplateOption {
  const fields = t.endpoint ? endpointToFields(t.endpoint) : emptyTemplate
  return {
    key: t.key,
    name: t.name,
    description: t.description,
    fields: { ...fields, key: t.key, name: t.name, description: t.description },
  }
}

export function fieldsToTemplate(f: EndpointFields): CheckTemplate {
  return create(CheckTemplateSchema, {
    key: f.key.trim(),
    name: f.name.trim(),
    description: f.description.trim(),
    endpoint: fieldsToEndpoint({ ...f, ...noOwnFields }),
  })
}

// The endpoint's fields with the template's settings: everything but the
// fields the endpoint sets itself.
export function applyTemplate(current: EndpointFields, t: TemplateOption): EndpointFields {
  const own: OwnFields = {
    key: current.key,
    name: current.name,
    site: current.site,
    description: current.description,
    links: current.links,
    url: current.url,
    dnsName: current.dnsName,
    token: current.token,
    paused: current.paused,
    disabled: current.disabled,
  }
  return { ...t.fields, ...own }
}

// Example URLs for each type, as the URL field's placeholder.
const URL_EXAMPLES: Record<string, string> = {
  http: "https://example.com/health",
  tcp: "tcp://db.example.com:5432",
  dns: "dns://1.1.1.1",
  icmp: "icmp://10.0.0.1",
  ssh: "ssh://bastion.example.com",
  tls: "tls://mail.example.com:465",
  starttls: "starttls://mail.example.com:587",
  websocket: "wss://example.com/ws",
  grpc: "grpcs://orders.example.com:443",
}

export const urlExample = (type: string) => URL_EXAMPLES[type] ?? URL_EXAMPLES.http

const URL_SCHEMES: Record<string, RegExp> = {
  http: /^https?:\/\/\S+$/i,
  tcp: /^tcp:\/\/\S+$/i,
  dns: /^dns:\/\/\S+$/i,
  icmp: /^icmp:\/\/\S+$/i,
  ssh: /^ssh:\/\/\S+$/i,
  tls: /^tls:\/\/\S+$/i,
  starttls: /^starttls:\/\/\S+$/i,
  websocket: /^wss?:\/\/\S+$/i,
  grpc: /^grpcs?:\/\/\S+$/i,
}

// Whether the URL's scheme fits the type. A URL with another scheme would
// be checked with conditions written for a different type.
export const urlFitsType = (type: string, url: string) => (URL_SCHEMES[type] ?? URL_SCHEMES.http).test(url.trim())
