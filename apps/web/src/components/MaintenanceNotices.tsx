import { Wrench } from "lucide-react"
import type { EndpointView, MaintenanceView } from "@/lib/types"
import { formatWindow } from "./format"

// Maintenance in progress or coming up. now is null until the page has
// hydrated, so the server HTML and the first client render agree. The
// in-progress label appears after that.
export function MaintenanceNotices({
  notices,
  endpoints,
  now,
  onSelect,
}: {
  notices: MaintenanceView[]
  // To name what each window covers. Omitted on an endpoint's own page.
  endpoints?: EndpointView[]
  now: number | null
  // Called with an endpoint key when its name is clicked.
  onSelect?: (key: string) => void
}) {
  // The list comes from the last page load, so drop windows that have since
  // ended.
  const shown = now === null ? notices : notices.filter((m) => !m.end || Date.parse(m.end) > now)
  if (shown.length === 0) return null
  const names = new Map(endpoints?.map((e) => [e.key, e.name]))
  return (
    <ul className="argus-maintenance mb-6 space-y-2" aria-label="Maintenance">
      {shown.map((m) => {
        const active = now !== null && Date.parse(m.start) <= now
        const covered = endpoints && m.endpointKeys.length < endpoints.length ? m.endpointKeys : []
        return (
          <li
            key={m.key}
            className="argus-maintenance-notice flex gap-3 rounded-xl border border-maintenance/40 bg-maintenance/10 px-4 py-3 text-sm"
            data-maintenance={m.key}
            data-active={now === null ? undefined : active}
          >
            <Wrench className="mt-0.5 size-4 shrink-0 text-maintenance" aria-hidden />
            <div className="min-w-0 space-y-0.5">
              <div className="font-medium wrap-anywhere">
                {m.title || "Scheduled maintenance"}
                {now !== null && (
                  <span className="ml-2 text-xs font-normal text-muted-foreground">
                    {active ? "In progress" : "Upcoming"}
                  </span>
                )}
              </div>
              <div className="text-xs text-muted-foreground tabular-nums">{formatWindow(m.start, m.end)}</div>
              {m.description && <p className="wrap-anywhere text-muted-foreground">{m.description}</p>}
              {covered.length > 0 && (
                <p className="text-xs wrap-anywhere text-muted-foreground">
                  Affects{" "}
                  {covered.map((k, i) => (
                    <span key={k}>
                      {i > 0 && ", "}
                      {onSelect ? (
                        <button
                          type="button"
                          onClick={() => onSelect(k)}
                          className="argus-maintenance-endpoint text-foreground underline-offset-2 hover:underline"
                        >
                          {names.get(k) ?? k}
                        </button>
                      ) : (
                        (names.get(k) ?? k)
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
