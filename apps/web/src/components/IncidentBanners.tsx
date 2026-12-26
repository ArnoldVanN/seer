import { AlertTriangle, Megaphone } from "lucide-react"
import Link from "next/link"
import { incidentHref, isOpen, statusLabel } from "@/lib/incidents"
import type { EndpointView, IncidentView } from "@/lib/types"
import { formatInstant } from "./format"
import { IncidentMessage } from "./IncidentMessage"

// Open incidents and announcements, above a dashboard or an endpoint. now is
// null until the page has hydrated, and the list comes from the last page
// load, so those that have ended since are dropped after that.
export function IncidentBanners({
  incidents,
  linkBase,
  now,
  endpoints,
  onSelect,
}: {
  incidents: IncidentView[]
  linkBase: string
  now: number | null
  // The dashboard's shown endpoints. Clicking an affected endpoint among them
  // reveals its row through onSelect. The others, on another dashboard or
  // disabled, are named without a link.
  endpoints?: EndpointView[]
  // Omitted on an endpoint's own page, which doesn't name it.
  onSelect?: (key: string) => void
}) {
  const shown = now === null ? incidents : incidents.filter((i) => isOpen(i, now))
  const here = new Set(endpoints?.map((e) => e.key))
  if (shown.length === 0) return null
  return (
    <ul className="argus-incidents mb-6 space-y-2" aria-label="Incidents">
      {shown.map((i) => {
        const latest = i.updates[0]
        const Icon = i.kind === "announcement" ? Megaphone : AlertTriangle
        const label = statusLabel(i.kind, i.status)
        return (
          <li
            key={i.id}
            className="argus-incident flex gap-3 rounded-xl border px-4 py-3 text-sm"
            data-incident={i.id}
            data-kind={i.kind}
            data-status={i.status ?? undefined}
          >
            <Icon className="argus-incident-icon mt-0.5 size-4 shrink-0" aria-hidden />
            <div className="min-w-0 flex-1 space-y-1">
              <div className="flex flex-wrap items-baseline gap-x-2">
                <Link
                  href={incidentHref(linkBase, i.id)}
                  className="argus-incident-title font-medium wrap-anywhere hover:underline"
                >
                  {i.title}
                </Link>
                {i.kind === "incident" && (
                  <span className="argus-incident-status text-xs font-medium" data-status={i.status ?? undefined}>
                    {label}
                  </span>
                )}
              </div>
              {latest && (
                <>
                  <IncidentMessage
                    kind={i.kind}
                    title={i.title}
                    message={latest.message}
                    postedAt={latest.postedAt}
                    href={incidentHref(linkBase, i.id)}
                    className="line-clamp-3 text-muted-foreground"
                  />
                  <p className="text-xs text-muted-foreground tabular-nums">
                    {i.updates.length > 1 ? "Updated " : "Posted "}
                    {formatInstant(latest.postedAt)}
                  </p>
                </>
              )}
              {onSelect && i.endpoints.length > 0 && (
                <p className="text-xs wrap-anywhere text-muted-foreground">
                  Affects{" "}
                  {i.endpoints.map((e, n) => (
                    <span key={e.key}>
                      {n > 0 && ", "}
                      {here.has(e.key) ? (
                        <button
                          type="button"
                          onClick={() => onSelect(e.key)}
                          className="argus-incident-endpoint text-foreground underline-offset-2 hover:underline"
                        >
                          {e.name}
                        </button>
                      ) : (
                        <span className="argus-incident-endpoint text-foreground">{e.name}</span>
                      )}
                    </span>
                  ))}
                </p>
              )}
            </div>
          </li>
        )
      })}
    </ul>
  )
}
