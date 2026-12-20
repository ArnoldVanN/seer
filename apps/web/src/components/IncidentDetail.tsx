import { AlertTriangle, Megaphone } from "lucide-react"
import Link from "next/link"
import { historyHref, statusLabel } from "@/lib/incidents"
import type { IncidentView } from "@/lib/types"
import { formatInstant } from "./format"
import { IncidentTimeline } from "./IncidentTimeline"

export function IncidentDetail({ incident: i, linkBase }: { incident: IncidentView; linkBase: string }) {
  const Icon = i.kind === "announcement" ? Megaphone : AlertTriangle
  return (
    <article
      className="seer-incident-detail space-y-6"
      data-incident={i.id}
      data-kind={i.kind}
      data-status={i.status ?? undefined}
    >
      <div>
        <Link href={historyHref(linkBase)} className="seer-back text-sm text-muted-foreground hover:text-foreground">
          ← Incident history
        </Link>
        <h1 className="seer-dashboard-title mt-3 flex items-start gap-2.5 text-2xl font-semibold wrap-anywhere">
          <Icon className="mt-1.5 size-5 shrink-0 text-muted-foreground" aria-hidden />
          {i.title}
        </h1>
        <p className="mt-2 text-sm text-muted-foreground">
          <span className="seer-incident-status font-medium" data-status={i.status ?? undefined}>
            {i.kind === "announcement"
              ? i.status === "resolved"
                ? "Ended"
                : "Announcement"
              : statusLabel(i.kind, i.status)}
          </span>
          {" · Started "}
          <time dateTime={i.startedAt}>{formatInstant(i.startedAt)}</time>
          {i.resolvedAt && (
            <>
              {i.kind === "announcement" ? " · Ended " : " · Resolved "}
              <time dateTime={i.resolvedAt}>{formatInstant(i.resolvedAt)}</time>
            </>
          )}
        </p>
        {i.endpoints.length > 0 && (
          <p className="seer-incident-endpoints mt-1 text-sm wrap-anywhere text-muted-foreground">
            Affects{" "}
            {i.endpoints.map((e, n) => (
              <span key={e.key}>
                {n > 0 && ", "}
                {e.enabled ? (
                  <Link href={`${linkBase}/e/${e.key}`} className="text-foreground underline-offset-2 hover:underline">
                    {e.name}
                  </Link>
                ) : (
                  <span className="text-foreground">{e.name}</span>
                )}
              </span>
            ))}
          </p>
        )}
      </div>
      <IncidentTimeline incident={i} />
    </article>
  )
}
