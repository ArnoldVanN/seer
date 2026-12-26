import { timestampDate } from "@bufbuild/protobuf/wkt"
import { KeyRoundIcon } from "lucide-react"
import { Suspense } from "react"
import { DashboardSkeleton, EmptyState } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { adminClient, secretClient } from "@/lib/api"
import { configBase, endpointHref, requireEditor, secretsHref, siteHref, targetHref } from "@/lib/editor"
import { ConfigNav } from "../ConfigNav"
import { NotEditor } from "../NotEditor"
import { siteKeys } from "../sites/options"
import { KeyRotationBanner } from "./KeyRotationBanner"
import { NewSecretButton } from "./NewSecretButton"
import { SecretTable } from "./SecretTable"

export default function Page() {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <Secrets />
    </Suspense>
  )
}

const updated = new Intl.DateTimeFormat("en", { dateStyle: "medium", timeStyle: "short", timeZone: "UTC" })

async function Secrets() {
  const base = configBase()
  const viewer = await requireEditor(secretsHref(base))
  if (!viewer) return <NotEditor />
  const [{ enabled, secrets, keyRotation }, { sites }] = await Promise.all([
    secretClient(viewer).listSecrets({}),
    adminClient(viewer).listSites({}),
  ])

  return (
    <div className="argus-config grid gap-6">
      <ConfigNav base={base} active="secrets" />
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold">Secrets</h1>
          <p className="text-sm text-muted-foreground">
            Credentials that definitions reference as {"${secret:NAME}"}, in endpoint URLs, bodies, tokens and headers,
            and in alert target URLs and headers. Argus stores them encrypted, and their values can&apos;t be read back.
            A token, webhook URL or credential header pasted into a form is stored here automatically.
          </p>
        </div>
        <NewSecretButton sites={siteKeys(sites)} disabled={!enabled} />
      </div>
      {!enabled && (
        <Alert>
          <KeyRoundIcon />
          <AlertDescription>
            Argus has no secrets store because ARGUS_SECRETS_KEY isn&apos;t set in its environment. Set it to a random
            value of at least 32 characters, such as the output of openssl rand -base64 32. Until then, the editor
            stores credentials unencrypted, and {"${secret:NAME}"} references don&apos;t resolve.
          </AlertDescription>
        </Alert>
      )}
      <KeyRotationBanner rotation={keyRotation} />
      {enabled &&
        (secrets.length === 0 ? (
          <EmptyState>No secrets. Paste a credential into an endpoint or alert target, or create one here.</EmptyState>
        ) : (
          <SecretTable
            rows={secrets.map((s) => ({
              name: s.name,
              site: s.site,
              updated: s.updatedAt ? `${updated.format(timestampDate(s.updatedAt))} UTC` : "",
              usedBy: s.usedBy.map((u) =>
                u.kind === "endpoint"
                  ? { label: `endpoint ${u.key}`, href: endpointHref(base, u.key) }
                  : u.kind === "site"
                    ? { label: `site ${u.key}'s repository`, href: siteHref(base, u.key) }
                    : { label: `alert target ${u.key}`, href: targetHref(base, u.key) },
              ),
            }))}
          />
        ))}
    </div>
  )
}
