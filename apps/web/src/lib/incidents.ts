import type { IncidentStatus, IncidentView } from "./types"

const STATUS_LABELS: Record<IncidentStatus, string> = {
  investigating: "Investigating",
  identified: "Identified",
  monitoring: "Monitoring",
  resolved: "Resolved",
}

// An announcement's updates have no status, and the one that ends it reads
// as ended rather than resolved.
export function statusLabel(kind: IncidentView["kind"], status: IncidentStatus | null): string {
  if (kind === "announcement") return status === "resolved" ? "Ended" : "Update"
  return status ? STATUS_LABELS[status] : ""
}

export const incidentHref = (linkBase: string, id: string) => `${linkBase}/incidents/${id}`

export const historyHref = (linkBase: string) => `${linkBase}/incidents`

// Whether a status page shows it as open at now: not resolved, and for an
// announcement, not past its end.
export const isOpen = (i: IncidentView, now: number) => !i.resolvedAt && (!i.endsAt || Date.parse(i.endsAt) > now)
