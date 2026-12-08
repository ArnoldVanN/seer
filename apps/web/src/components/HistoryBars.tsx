"use client"

import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react"
import { createPortal } from "react-dom"
import { cn } from "@/lib/utils"
import type { Bucket } from "@/lib/types"
import { bucketMs, formatBucket, formatUptime } from "./format"

type Level = "none" | "ok" | "maintenance" | "partial" | "down"

// Maintenance outranks ok but not failures, so a window stays visible when the
// bar also covers time around it, unless the other checks failed.
const RANK: Record<Level, number> = { none: 0, ok: 1, maintenance: 2, partial: 3, down: 4 }

function level(b: Bucket): Level {
  if (b.checks === 0) return b.maintenance > 0 ? "maintenance" : "none"
  const r = b.successes / b.checks
  if (r === 1) return b.maintenance > 0 ? "maintenance" : "ok"
  if (r >= 0.5) return "partial"
  return "down"
}

// A bar covers one or more adjacent buckets. Its level is the worst of theirs,
// so a short outage stays visible when the bar spans hours; `worst` is that
// bucket, for the hover card.
type Bar = {
  start: string
  span: number
  checks: number
  successes: number
  maintenance: number
  avgMs: number
  level: Level
  worst: Bucket | null
}

const MIN_BAR_PX = 4
// Until the row is measured (on the server, and before hydration), size bars
// for a phone-width row so the first paint never overflows.
const DEFAULT_WIDTH_PX = 320

// Groups are aligned to absolute time rather than to the newest bucket, so a
// bar keeps its edges as the window slides; the oldest and newest bars may be
// partial.
function mergeBuckets(history: Bucket[], perBar: number, stride: number): Bar[] {
  const width = perBar * stride
  const bars: Bar[] = []
  let group: Bucket[] = []
  let groupId: number | null = null
  const flush = () => {
    if (group.length === 0) return
    let checks = 0
    let successes = 0
    let maintenance = 0
    let rtSum = 0
    let lvl: Level = "none"
    let worst: Bucket | null = null
    for (const b of group) {
      checks += b.checks
      successes += b.successes
      maintenance += b.maintenance
      rtSum += b.avgMs * b.successes
      const l = level(b)
      if (RANK[l] > RANK[lvl]) lvl = l
      if (b.checks > 0 && (!worst || b.successes / b.checks < worst.successes / worst.checks)) worst = b
    }
    bars.push({
      start: group[0].start,
      span: group.length * stride,
      checks,
      successes,
      maintenance,
      avgMs: successes > 0 ? rtSum / successes : 0,
      level: lvl,
      worst: group.length > 1 ? worst : null,
    })
  }
  for (const b of history) {
    const id = Math.floor(Date.parse(b.start) / width)
    if (id !== groupId) {
      flush()
      group = []
      groupId = id
    }
    group.push(b)
  }
  flush()
  return bars
}

function layout(history: Bucket[], width: number, gap: number, stride: number): Bar[] {
  if (history.length === 0) return []
  const fit = Math.max(1, Math.floor((width + gap) / (MIN_BAR_PX + gap)))
  // Time-aligned groups can leave a partial bar at each end, one more than
  // an even split, so size groups for one bar fewer than fit.
  const perBar = fit >= history.length ? 1 : Math.ceil(history.length / Math.max(1, fit - 1))
  return mergeBuckets(history, perBar, stride)
}

// Half the hover card's max width (max-w-56) plus a small gutter, so it never
// runs off the side of the viewport.
const HALF_CARD_PX = 120

type Hover = { start: string; x: number; top: number; bottom: number }

// One shared hover card per row rather than a tooltip per bar, since a
// dashboard can have thousands of bars. It is portaled to <body> with fixed
// positioning so containers with overflow-hidden (cards) don't clip it.
export function HistoryBars({ history, className }: { history: Bucket[]; className?: string }) {
  const ref = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState({ width: DEFAULT_WIDTH_PX, gap: 3 })
  const [hover, setHover] = useState<Hover | null>(null)
  const stride = bucketMs(history)

  // The gap is read from the computed style so a theme's own gap is honoured.
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => {
      const gap = parseFloat(getComputedStyle(el).columnGap) || 0
      setSize((s) => (s.width === el.clientWidth && s.gap === gap ? s : { width: el.clientWidth, gap }))
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  const bars = useMemo(() => layout(history, size.width, size.gap, stride), [history, size, stride])
  const b = hover && bars.find((bar) => bar.start === hover.start)

  // Fixed coordinates go stale on scroll and resize, so hide the card instead.
  useEffect(() => {
    if (!hover) return
    const hide = () => setHover(null)
    window.addEventListener("scroll", hide, { passive: true, capture: true })
    window.addEventListener("resize", hide)
    return () => {
      window.removeEventListener("scroll", hide, { capture: true })
      window.removeEventListener("resize", hide)
    }
  }, [hover])

  return (
    <div className={cn("relative", className)} onMouseLeave={() => setHover(null)}>
      <div
        ref={ref}
        className="seer-history flex h-7 gap-[3px] overflow-hidden"
        role="img"
        aria-label="Availability history"
      >
        {bars.map((bar) => (
          <span
            key={bar.start}
            className="seer-history-bar min-w-0 flex-1 rounded-[2px] transition-opacity hover:opacity-70"
            data-level={bar.level}
            onMouseEnter={(ev) => {
              const r = ev.currentTarget.getBoundingClientRect()
              setHover({ start: bar.start, x: r.left + r.width / 2, top: r.top, bottom: r.bottom })
            }}
          />
        ))}
      </div>
      {b &&
        hover &&
        createPortal(
          <HoverCard bar={b} stride={stride} hover={hover} />,
          document.body,
        )}
    </div>
  )
}

function HoverCard({ bar: b, stride, hover }: { bar: Bar; stride: number; hover: Hover }) {
  const left = Math.min(Math.max(hover.x, HALF_CARD_PX), window.innerWidth - HALF_CARD_PX)
  // Above the bar unless that would leave the viewport, then below.
  const above = hover.top > 72
  const w = b.worst
  return (
    <div
      className="seer-history-tooltip pointer-events-none fixed z-50 w-max max-w-56 -translate-x-1/2 rounded-md border bg-popover px-2.5 py-1.5 text-xs text-popover-foreground shadow-md"
      style={
        above
          ? { left, bottom: window.innerHeight - hover.top + 8 }
          : { left, top: hover.bottom + 8 }
      }
    >
      <div className="font-medium">{formatBucket(b.start, b.span)}</div>
      {b.checks > 0 && (
        <div className="text-muted-foreground">
          {formatUptime(b.successes / b.checks, b.checks)} up · {b.successes}/{b.checks} checks
          {b.successes > 0 && ` · avg ${Math.round(b.avgMs)} ms`}
        </div>
      )}
      {w && w.successes < w.checks && (
        <div className="text-muted-foreground">
          Worst: {formatUptime(w.successes / w.checks, w.checks)} up, {formatBucket(w.start, stride)}
        </div>
      )}
      {b.maintenance > 0 && (
        <div className="text-muted-foreground">
          Maintenance · {b.maintenance} {b.maintenance === 1 ? "check" : "checks"} not counted
        </div>
      )}
      {b.checks === 0 && b.maintenance === 0 && <div className="text-muted-foreground">No data</div>}
    </div>
  )
}
