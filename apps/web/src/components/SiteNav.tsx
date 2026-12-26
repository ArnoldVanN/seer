"use client"

import { ChevronDownIcon, LogOutIcon } from "lucide-react"
import Link from "next/link"
import { usePathname } from "next/navigation"
import { useRef } from "react"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { isUnder } from "@/lib/routing"
import { cn } from "@/lib/utils"

export type NavItem = {
  label: string
  href: string
  // Paths the item is current for: exactly, or any path below them.
  exact: string[]
  under: string[]
}

export type SiteNavProps = {
  links: NavItem[]
  // Empty for viewers who can't edit config.
  config: NavItem[]
  // Links after the config menu, empty for viewers who aren't admins.
  admin: NavItem[]
  account: { name: string; role: string }
}

// The header's navigation, shown whenever there's a session, on public
// pages too.
export function SiteNav({ links, config, admin, account }: SiteNavProps) {
  const pathname = usePathname()
  const current = (item: NavItem) => item.exact.includes(pathname) || item.under.some((p) => isUnder(pathname, p))
  const configCurrent = config.some(current)
  const formRef = useRef<HTMLFormElement>(null)

  return (
    <nav aria-label="Main" className="argus-nav flex flex-1 items-center justify-end gap-1 sm:justify-between">
      <div className="hidden items-center gap-1 sm:flex">
        {links.map((l) => (
          <BarLink key={l.href} item={l} current={current(l)} />
        ))}
        {config.length > 0 && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" size="sm" className={cn("argus-nav-config", navClass(configCurrent))}>
                Config
                <ChevronDownIcon data-icon="inline-end" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-44">
              {config.map((c) => (
                <MenuLink key={c.href} item={c} current={current(c)} />
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
        )}
        {admin.map((l) => (
          <BarLink key={l.href} item={l} current={current(l)} />
        ))}
      </div>

      <form ref={formRef} action="/auth/logout" method="post" hidden />
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="sm" className="argus-account text-muted-foreground">
            <span
              aria-hidden
              className="flex size-5 items-center justify-center rounded-full bg-primary text-[0.65rem] font-semibold text-primary-foreground"
            >
              {initials(account.name)}
            </span>
            <span className="max-w-40 truncate text-foreground">{account.name}</span>
            <ChevronDownIcon data-icon="inline-end" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="argus-account-menu w-56">
          <DropdownMenuLabel className="grid">
            <span className="truncate text-sm font-medium text-foreground">{account.name}</span>
            {account.role && <span className="text-xs font-normal">{account.role}</span>}
          </DropdownMenuLabel>
          {/* The header's links don't fit on small screens. */}
          <div className="sm:hidden">
            <DropdownMenuSeparator />
            <DropdownMenuGroup>
              {links.map((l) => (
                <MenuLink key={l.href} item={l} current={current(l)} />
              ))}
            </DropdownMenuGroup>
            {config.length > 0 && (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuLabel>Config</DropdownMenuLabel>
                <DropdownMenuGroup>
                  {config.map((c) => (
                    <MenuLink key={c.href} item={c} current={current(c)} />
                  ))}
                </DropdownMenuGroup>
              </>
            )}
            {admin.length > 0 && (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuGroup>
                  {admin.map((l) => (
                    <MenuLink key={l.href} item={l} current={current(l)} />
                  ))}
                </DropdownMenuGroup>
              </>
            )}
          </div>
          <DropdownMenuSeparator />
          <DropdownMenuItem onSelect={() => formRef.current?.requestSubmit()}>
            <LogOutIcon />
            Sign out
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </nav>
  )
}

function BarLink({ item, current }: { item: NavItem; current: boolean }) {
  return (
    <Button asChild variant="ghost" size="sm" className={cn("argus-nav-link", navClass(current))}>
      <Link href={item.href} aria-current={current ? "page" : undefined}>
        {item.label}
      </Link>
    </Button>
  )
}

function MenuLink({ item, current }: { item: NavItem; current: boolean }) {
  return (
    <DropdownMenuItem asChild className={cn(current && "bg-muted font-medium")}>
      <Link href={item.href} aria-current={current ? "page" : undefined}>
        {item.label}
      </Link>
    </DropdownMenuItem>
  )
}

const navClass = (current: boolean) => (current ? "bg-muted text-foreground" : "text-muted-foreground")

function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  return ((parts[0]?.[0] ?? "") + (parts.length > 1 ? parts[parts.length - 1][0] : "")).toUpperCase() || "?"
}
