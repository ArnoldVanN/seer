import Link from "next/link"
import { cn } from "@/lib/utils"
import { dashboardsHref } from "@/lib/editor"

export function ConfigNav({ base, active }: { base: string; active: "endpoints" | "dashboards" }) {
  const tabs = [
    { id: "endpoints", label: "Endpoints", href: base },
    { id: "dashboards", label: "Dashboards", href: dashboardsHref(base) },
  ] as const
  return (
    <nav aria-label="Config" className="seer-config-nav flex gap-1 border-b">
      {tabs.map((t) => (
        <Link
          key={t.id}
          href={t.href}
          aria-current={t.id === active ? "page" : undefined}
          className={cn(
            "-mb-px border-b-2 px-3 py-2 text-sm font-medium",
            t.id === active ? "border-primary text-foreground" : "border-transparent text-muted-foreground hover:text-foreground",
          )}
        >
          {t.label}
        </Link>
      ))}
    </nav>
  )
}
