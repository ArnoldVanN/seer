import Link from "next/link"
import { Skeleton } from "@/components/ui/skeleton"
import { historyHref } from "@/lib/incidents"
import type { DashboardSummary, DashboardView, Range } from "@/lib/types"
import type { View } from "@/lib/views"
import { DashboardTabs } from "./DashboardTabs"
import { LiveDashboard } from "./LiveDashboard"
import { RangePicker } from "./RangePicker"
import { ViewSwitch } from "./ViewSwitch"

export function DashboardPage({
  dashboard,
  dashboards,
  pickedRange,
  scope,
  linkBase,
  pagePath,
  view = null,
}: {
  dashboard: DashboardView
  dashboards: DashboardSummary[]
  // The range from the URL, if any; the dashboard's own default otherwise.
  pickedRange: Range | undefined
  scope: "public" | "private"
  linkBase: string
  pagePath: string
  // The view switch's current view, null to omit the switch.
  view?: View | null
}) {
  // With tabs, the current tab names the dashboard, so the heading is only
  // read by screen readers.
  const tabs = dashboards.length > 1
  return (
    <>
      {/* React hoists this into <head>; the precedence puts it after the
          site's /custom.css. */}
      {dashboard.customCss && (
        <style href={`argus-dashboard-${dashboard.key}`} precedence="dashboard">
          {dashboard.customCss}
        </style>
      )}
      {/* Keyed so switching dashboards resets search, filters and live state. */}
      <LiveDashboard
        key={dashboard.key}
        initial={dashboard}
        scope={scope}
        linkBase={linkBase}
        range={dashboard.range}
        tabs={
          tabs && (
            <div className="argus-switcher mb-4 border-b">
              <h1 className="argus-dashboard-title sr-only">{dashboard.title}</h1>
              <DashboardTabs
                dashboards={dashboards}
                current={dashboard.key}
                linkBase={linkBase}
                pickedRange={pickedRange}
              />
            </div>
          )
        }
        heading={
          (!tabs || dashboard.description) && (
            <div className="min-w-0">
              {!tabs && (
                <h1 className="argus-dashboard-title text-2xl font-semibold wrap-anywhere">{dashboard.title}</h1>
              )}
              {dashboard.description && (
                <p className="argus-dashboard-description text-sm wrap-anywhere text-muted-foreground">
                  {dashboard.description}
                </p>
              )}
            </div>
          )
        }
        controls={
          <>
            {view && <ViewSwitch current={view} />}
            <RangePicker current={dashboard.range} base={pagePath} />
          </>
        }
      />
      <p className="argus-history-link mt-8 flex justify-center gap-4 text-sm">
        <Link href={historyHref(linkBase)} className="text-muted-foreground hover:text-foreground hover:underline">
          Incident history
        </Link>
        {/* Subscribers get what the public pages show. */}
        {linkBase === "" && (
          <Link
            href="/subscribe"
            className="argus-subscribe-link text-muted-foreground hover:text-foreground hover:underline"
          >
            Subscribe to updates
          </Link>
        )}
      </p>
    </>
  )
}

export function DashboardSkeleton() {
  return (
    <div className="argus-dashboard argus-skeleton space-y-6" aria-busy="true">
      <Skeleton className="h-14 w-full rounded-xl" />
      <Skeleton className="h-8 w-48" />
      <Skeleton className="h-40 w-full rounded-xl" />
    </div>
  )
}

export function EmptyState({ title, children }: { title?: string; children: React.ReactNode }) {
  return (
    <div className="argus-empty py-12 text-center text-muted-foreground">
      {title && <h1 className="mb-2 text-2xl font-semibold wrap-anywhere text-foreground">{title}</h1>}
      <p>{children}</p>
    </div>
  )
}
