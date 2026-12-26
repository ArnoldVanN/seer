import { statusLabel } from "@/lib/incidents"
import type { IncidentView } from "@/lib/types"
import { formatInstant } from "./format"

// An incident's updates, newest first.
export function IncidentTimeline({ incident }: { incident: IncidentView }) {
  return (
    <ol className="argus-incident-timeline space-y-5 border-l pl-5">
      {incident.updates.map((u) => (
        <li key={u.id} className="argus-incident-update relative" data-status={u.status ?? undefined}>
          <span
            aria-hidden
            className="absolute top-1.5 -left-[1.6rem] size-2.5 rounded-full border-2 border-background bg-muted-foreground"
          />
          <div className="flex flex-wrap items-baseline gap-x-2 text-sm">
            <span className="argus-incident-status font-medium" data-status={u.status ?? undefined}>
              {statusLabel(incident.kind, u.status)}
            </span>
            <time dateTime={u.postedAt} className="text-xs text-muted-foreground tabular-nums">
              {formatInstant(u.postedAt)}
            </time>
          </div>
          <p className="argus-incident-message mt-1 text-sm whitespace-pre-line wrap-anywhere">{u.message}</p>
        </li>
      ))}
    </ol>
  )
}
