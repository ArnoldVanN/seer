"use client"

import Link from "next/link"
import { useEffect, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog"
import { cn } from "cn"
import type { IncidentView } from "@/lib/types"
import { formatInstant } from "./format"

// The latest update's message, clamped to a few lines by className. When the
// clamp cuts it off, a Read more button opens the whole message in a dialog.
export function IncidentMessage({
  kind,
  title,
  message,
  postedAt,
  href,
  className,
}: {
  kind: IncidentView["kind"]
  title: string
  message: string
  postedAt: string
  href: string
  className: string
}) {
  const ref = useRef<HTMLParagraphElement>(null)
  const [clamped, setClamped] = useState(false)

  useEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => setClamped(el.scrollHeight > el.clientHeight + 1)
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(el)
    return () => observer.disconnect()
  }, [message])

  return (
    <div>
      <p ref={ref} className={cn("argus-incident-message whitespace-pre-line wrap-anywhere", className)}>
        {message}
      </p>
      {clamped && (
        <Dialog>
          <DialogTrigger asChild>
            <Button variant="link" size="sm" className="argus-incident-more h-auto p-0 text-xs">
              Read more
            </Button>
          </DialogTrigger>
          <DialogContent className="sm:max-w-xl">
            <DialogHeader>
              <DialogTitle className="pr-6 wrap-anywhere">{title}</DialogTitle>
              <DialogDescription>
                <time dateTime={postedAt}>{formatInstant(postedAt)}</time>
              </DialogDescription>
            </DialogHeader>
            <p className="max-h-[60vh] overflow-y-auto text-sm whitespace-pre-line wrap-anywhere">{message}</p>
            <DialogFooter>
              <Button variant="outline" asChild>
                <Link href={href}>{kind === "announcement" ? "View announcement" : "View incident"}</Link>
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
    </div>
  )
}
