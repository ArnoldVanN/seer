import { Code, ConnectError } from "@connectrpc/connect"
import Link from "next/link"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { formatInstant } from "@/components/format"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { adminClient, incidentClient } from "@/lib/api"
import { toIncident } from "@/lib/convert"
import type { Item } from "@argus/protos/items"
import { requestHost } from "@/lib/data"
import { privateBase } from "@/lib/routing"
import type { IncidentView } from "@/lib/types"
import { configBase, editIncidentHref, freshFormKey, incidentsHref, requireEditor } from "@/lib/editor"
import { detailsFields, nextStatus } from "@/lib/incident-form"
import { incidentHref, isOpen, statusLabel } from "@/lib/incidents"
import { canonicalRefs, refSet } from "@/lib/refs"
import { endpointOptions } from "../../dashboards/endpoint-options"
import { NotEditor } from "../../NotEditor"
import { DeleteIncident } from "../DeleteIncident"
import { DetailsForm } from "../DetailsForm"
import { Timeline } from "../Timeline"
import { UpdateForm } from "../UpdateForm"

// The incident's page on its site's status pages, or null before it starts,
// when they don't show it yet. Another site's page is on one of its hosts.
// The implicit site answers every host, including this one.
function statusPageHref(site: Item | undefined, host: string, i: IncidentView, now: number): string | null {
  if (!site || Date.parse(i.startedAt) > now) return null
  const path = incidentHref(site.private ? privateBase() : "", i.id)
  const own = site.hosts.length === 0 || site.hosts.includes(host.replace(/:\d+$/, ""))
  return own ? path : `//${site.hosts[0]}${path}`
}

export default function Page(props: PageProps<"/private-view/config/incidents/[id]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <EditIncident {...props} />
    </Suspense>
  )
}

async function EditIncident({ params }: PageProps<"/private-view/config/incidents/[id]">) {
  const { id } = await params
  if (!/^\d{1,18}$/.test(id)) notFound()
  const base = configBase()
  const viewer = await requireEditor(editIncidentHref(base, id))
  if (!viewer) return <NotEditor />
  const api = adminClient(viewer)
  const [{ incident: pb }, { endpoints }, { sites }, host] = await Promise.all([
    incidentClient(viewer)
      .getIncident({ id: BigInt(id) })
      .catch((err) => {
        if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
        throw err
      }),
    api.listEndpoints({}),
    api.listSites({}),
    requestHost(),
  ])
  if (!pb) notFound()
  const i = toIncident(pb)
  const now = new Date().getTime()
  const open = isOpen(i, now)
  const page = statusPageHref(
    sites.find((s) => s.key === pb.site),
    host,
    i,
    now,
  )
  const kind = i.kind === "announcement" ? "Announcement" : "Incident"

  return (
    <div className="argus-config grid max-w-3xl gap-6">
      <div>
        <Link href={incidentsHref(base)} className="argus-back text-sm text-muted-foreground hover:text-foreground">
          ← Incidents
        </Link>
        <h1 className="mt-3 text-2xl font-semibold wrap-anywhere">{i.title}</h1>
        <p className="mt-1 text-sm text-muted-foreground">
          {kind} on site {pb.site} ·{" "}
          {open ? statusLabel(i.kind, i.status) || "Open" : i.kind === "announcement" ? "Ended" : "Resolved"} · Started{" "}
          {formatInstant(i.startedAt)}
          {page && (
            <>
              {" · "}
              <a href={page} className="underline-offset-2 hover:underline">
                Status page
              </a>
            </>
          )}
        </p>
      </div>
      <Card>
        <CardHeader>
          <CardTitle>Post an update</CardTitle>
        </CardHeader>
        <CardContent>
          <UpdateForm
            key={freshFormKey()}
            kind={i.kind}
            incidentId={i.id}
            initial={{ status: nextStatus(i), message: "", timezone: "UTC", postedAt: "", notify: true }}
          />
        </CardContent>
      </Card>
      <section className="grid gap-3">
        <h2 className="text-lg font-semibold">Timeline</h2>
        <Timeline incident={i} />
      </section>
      <DetailsForm
        key={freshFormKey()}
        id={i.id}
        initial={detailsFields(i, canonicalRefs(pb.site, pb.endpointKeys, refSet(endpoints)))}
        endpoints={endpointOptions(endpoints)}
      />
      <DeleteIncident id={i.id} title={i.title} />
    </div>
  )
}
