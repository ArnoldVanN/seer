import { GlobeIcon, LockIcon } from "lucide-react"
import Link from "next/link"
import { privateBase } from "@/lib/routing"
import { cn } from "@/lib/utils"
import type { View } from "@/lib/views"

export function ViewSwitch({ current }: { current: View }) {
  const views = [
    { id: "public", label: "Public", href: "/", icon: GlobeIcon },
    { id: "private", label: "Private", href: privateBase(), icon: LockIcon },
  ] as const
  return (
    <nav aria-label="View" className="argus-view-switch inline-flex shrink-0 rounded-lg border bg-card p-0.5">
      {views.map((v) => (
        <Link
          key={v.id}
          href={v.href}
          aria-current={v.id === current ? "page" : undefined}
          data-view={v.id}
          title={v.label}
          className={cn(
            "argus-view inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground",
            v.id === current && "bg-muted text-foreground",
          )}
        >
          <v.icon className="size-3.5" aria-hidden />
          {/* Icons alone on small screens, so the switch fits beside the range picker. */}
          <span className="max-sm:sr-only">{v.label}</span>
        </Link>
      ))}
    </nav>
  )
}
