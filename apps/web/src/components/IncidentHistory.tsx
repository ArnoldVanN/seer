import Link from "next/link"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { historyHref, incidentHref, statusLabel } from "@/lib/incidents"
import type { IncidentView } from "@/lib/types"
import { EmptyState } from "./DashboardPage"
import { formatWindow } from "./format"
import { IncidentMessage } from "./IncidentMessage"

// When it stopped being shown: resolved, ended, or past an announcement's end.
const endOf = (i: IncidentView) => i.resolvedAt ?? (i.endsAt && Date.parse(i.endsAt) <= Date.now() ? i.endsAt : null)

const month = (iso: string) =>
  new Date(iso).toLocaleDateString("en-US", { month: "long", year: "numeric", timeZone: "UTC" })

// A site's incidents and announcements, newest first and grouped by the
// month they started in.
export function IncidentHistory({
  incidents,
  nextPageToken,
  linkBase,
  paged,
}: {
  incidents: IncidentView[]
  nextPageToken: string
  linkBase: string
  // Whether this is a later page than the first.
  paged: boolean
}) {
  const months: { title: string; incidents: IncidentView[] }[] = []
  for (const i of incidents) {
    const title = month(i.startedAt)
    if (months.at(-1)?.title !== title) months.push({ title, incidents: [] })
    months.at(-1)!.incidents.push(i)
  }
  return (
    <div className="argus-incident-history space-y-8">
      <div>
        <Link href={linkBase || "/"} className="argus-back text-sm text-muted-foreground hover:text-foreground">
          ← Back
        </Link>
        <div className="mt-3 flex flex-wrap items-center justify-between gap-3">
          <h1 className="argus-dashboard-title text-2xl font-semibold">Incident history</h1>
          {linkBase === "" && (
            <Button asChild variant="outline" size="sm" className="argus-subscribe-link">
              <Link href="/subscribe">Subscribe</Link>
            </Button>
          )}
        </div>
      </div>
      {months.length === 0 && <EmptyState>{paged ? "No older incidents." : "No incidents reported."}</EmptyState>}
      {months.map((m) => (
        <section key={m.title} className="argus-incident-month space-y-3">
          <h2 className="text-sm font-medium text-muted-foreground">{m.title}</h2>
          <Card className="py-0">
            <ul className="divide-y">
              {m.incidents.map((i) => (
                <li
                  key={i.id}
                  className="argus-incident-entry space-y-1 px-4 py-3.5"
                  data-kind={i.kind}
                  data-status={i.status ?? undefined}
                >
                  <div className="flex flex-wrap items-baseline gap-x-2">
                    <Link href={incidentHref(linkBase, i.id)} className="font-medium wrap-anywhere hover:underline">
                      {i.title}
                    </Link>
                    <span className="argus-incident-status text-xs font-medium" data-status={i.status ?? undefined}>
                      {i.kind === "announcement" ? "Announcement" : statusLabel(i.kind, i.status)}
                    </span>
                  </div>
                  {i.updates[0] && (
                    <IncidentMessage
                      kind={i.kind}
                      title={i.title}
                      message={i.updates[0].message}
                      postedAt={i.updates[0].postedAt}
                      href={incidentHref(linkBase, i.id)}
                      className="line-clamp-2 text-sm text-muted-foreground"
                    />
                  )}
                  <p className="text-xs wrap-anywhere text-muted-foreground tabular-nums">
                    {formatWindow(i.startedAt, endOf(i))}
                    {i.endpoints.length > 0 && ` · ${i.endpoints.map((e) => e.name).join(", ")}`}
                  </p>
                </li>
              ))}
            </ul>
          </Card>
        </section>
      ))}
      {(nextPageToken || paged) && (
        <nav className="argus-pagination flex justify-center gap-2" aria-label="Pages">
          {paged && (
            <Button asChild variant="outline" size="sm">
              <Link href={historyHref(linkBase)}>Newest</Link>
            </Button>
          )}
          {nextPageToken && (
            <Button asChild variant="outline" size="sm">
              <Link href={`${historyHref(linkBase)}?page=${encodeURIComponent(nextPageToken)}`}>Older</Link>
            </Button>
          )}
        </nav>
      )}
    </div>
  )
}
