import Link from "next/link"
import { cn } from "@/lib/utils"
import { CONFIG_SECTIONS, type ConfigSection } from "@/lib/editor"

export function ConfigNav({ base, active }: { base: string; active: ConfigSection }) {
  return (
    <nav aria-label="Config" className="argus-config-nav flex gap-1 border-b">
      {CONFIG_SECTIONS.map((t) => (
        <Link
          key={t.id}
          href={t.href(base)}
          aria-current={t.id === active ? "page" : undefined}
          className={cn(
            "-mb-px border-b-2 px-3 py-2 text-sm font-medium",
            t.id === active
              ? "border-primary text-foreground"
              : "border-transparent text-muted-foreground hover:text-foreground",
          )}
        >
          {t.label}
        </Link>
      ))}
    </nav>
  )
}
