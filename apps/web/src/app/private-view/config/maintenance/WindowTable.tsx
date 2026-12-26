"use client"

import {
  type ColumnDef,
  getCoreRowModel,
  getFilteredRowModel,
  getSortedRowModel,
  type SortingState,
  useReactTable,
} from "@tanstack/react-table"
import Link from "next/link"
import { useMemo, useState } from "react"
import { SortableTable } from "@/components/SortableTable"
import { Badge } from "@/components/ui/badge"
import type { WindowState } from "@/lib/maintenance-form"
import type { RowOrigin } from "@/lib/row-origin"
import { type Origin, OriginFilter, originColumn } from "../origin"

export type WindowRow = {
  key: string
  title: string
  href: string
  site: string
  schedule: string
  endpoints: number
  state: WindowState
  origin: RowOrigin
}

const STATE_ORDER: Record<WindowState, number> = { Active: 0, Scheduled: 1, Ended: 2 }

const columns: ColumnDef<WindowRow>[] = [
  {
    accessorKey: "key",
    header: "Window",
    cell: ({ row: { original: r } }) => (
      <div className="line-clamp-2 min-w-48 whitespace-normal wrap-anywhere">
        <Link href={r.href} className="font-medium hover:underline">
          {r.title || r.key}
        </Link>
        {r.title && <span className="ml-2 font-mono text-xs text-muted-foreground">{r.key}</span>}
      </div>
    ),
  },
  {
    accessorKey: "state",
    header: "State",
    sortingFn: (a, b) => STATE_ORDER[a.original.state] - STATE_ORDER[b.original.state],
    cell: ({ getValue }) => {
      const s = getValue<WindowState>()
      return <Badge variant={s === "Active" ? "default" : "outline"}>{s}</Badge>
    },
  },
  {
    accessorKey: "schedule",
    header: "Schedule",
    cell: ({ getValue }) => <span className="text-xs whitespace-normal">{getValue<string>()}</span>,
  },
  { accessorKey: "endpoints", header: "Endpoints" },
  {
    accessorKey: "site",
    header: "Site",
    cell: ({ getValue }) => getValue<string>() || <span className="text-muted-foreground">none</span>,
  },
  originColumn<WindowRow>(),
]

export function WindowTable({ rows }: { rows: WindowRow[] }) {
  "use no memo"
  const [sorting, setSorting] = useState<SortingState>([
    { id: "state", desc: false },
    { id: "key", desc: false },
  ])
  const [origin, setOrigin] = useState<Origin>("all")
  const columnFilters = useMemo(() => [{ id: "origin", value: origin }], [origin])

  // eslint-disable-next-line react-hooks/incompatible-library -- opted out above
  const table = useReactTable({
    data: rows,
    columns,
    state: { sorting, columnFilters },
    onSortingChange: setSorting,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
  })

  return (
    <div className="grid gap-3">
      <OriginFilter value={origin} onChange={setOrigin} rows={rows} />
      <SortableTable
        table={table}
        className="argus-config-table"
        empty="No maintenance windows here."
        muted={(r) => r.state === "Ended"}
      />
    </div>
  )
}
