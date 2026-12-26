import Link from "next/link"
import { cn } from "@/lib/utils"
import type { DashboardSummary, Range } from "@/lib/types"

export function DashboardTabs({
  dashboards,
  current,
  linkBase,
  pickedRange,
}: {
  dashboards: DashboardSummary[]
  current: string
  linkBase: string
  // A range picked in the URL carries over to the other tabs; without one,
  // each dashboard opens on its own default range.
  pickedRange?: Range
}) {
  const query = pickedRange ? `?range=${pickedRange}` : ""
  return (
    // overflow-x-auto alone also makes the nav scroll vertically, so a
    // sub-pixel overflow shows a scrollbar.
    <nav className="argus-tabs flex min-w-0 gap-1 overflow-x-auto overflow-y-hidden" aria-label="Dashboards">
      {dashboards.map((d, i) => {
        const active = d.key === current
        return (
          <Link
            key={d.key}
            // The view's root shows the first dashboard, so its tab links there
            // and its key stays out of the URL.
            href={`${i === 0 ? linkBase || "/" : `${linkBase}/d/${d.key}`}${query}`}
            className={cn(
              "argus-tab -mb-px max-w-64 shrink-0 truncate border-b-2 px-3 py-2 text-lg font-semibold whitespace-nowrap transition-colors outline-none focus-visible:rounded-t-md focus-visible:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:ring-inset",
              active
                ? "border-primary text-foreground"
                : "border-transparent text-muted-foreground hover:text-foreground",
            )}
            data-visibility={d.visibility}
            aria-current={active ? "page" : undefined}
            title={d.title}
          >
            {d.title}
          </Link>
        )
      })}
    </nav>
  )
}
