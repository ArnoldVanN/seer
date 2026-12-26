"use client"

import {
  type ColumnDef,
  getCoreRowModel,
  getSortedRowModel,
  type SortingState,
  useReactTable,
} from "@tanstack/react-table"
import Link from "next/link"
import { useState } from "react"
import { formatInstant } from "@/components/format"
import { SortableTable } from "@/components/SortableTable"
import { Badge } from "@/components/ui/badge"

export type IncidentRow = {
  id: string
  title: string
  href: string
  kind: "Incident" | "Announcement"
  status: string
  state: "Open" | "Scheduled" | "Closed"
  site: string
  startedAt: string
  updatedAt: string
}

const STATE_ORDER: Record<IncidentRow["state"], number> = { Open: 0, Scheduled: 1, Closed: 2 }

const columns: ColumnDef<IncidentRow>[] = [
  {
    accessorKey: "title",
    header: "Title",
    cell: ({ row: { original: r } }) => (
      <Link href={r.href} className="line-clamp-2 min-w-48 font-medium whitespace-normal wrap-anywhere hover:underline">
        {r.title}
      </Link>
    ),
  },
  {
    accessorKey: "state",
    header: "State",
    sortingFn: (a, b) => STATE_ORDER[a.original.state] - STATE_ORDER[b.original.state],
    cell: ({ row: { original: r } }) => (
      <Badge variant={r.state === "Open" ? "default" : "outline"}>{r.state === "Open" ? r.status : r.state}</Badge>
    ),
  },
  { accessorKey: "kind", header: "Type" },
  { accessorKey: "site", header: "Site" },
  {
    accessorKey: "startedAt",
    header: "Started",
    cell: ({ getValue }) => <span className="text-xs tabular-nums">{formatInstant(getValue<string>())}</span>,
  },
  {
    accessorKey: "updatedAt",
    header: "Last update",
    cell: ({ getValue }) => <span className="text-xs tabular-nums">{formatInstant(getValue<string>())}</span>,
  },
]

export function IncidentTable({ rows, showSite }: { rows: IncidentRow[]; showSite: boolean }) {
  "use no memo"
  const [sorting, setSorting] = useState<SortingState>([
    { id: "state", desc: false },
    { id: "startedAt", desc: true },
  ])
  // eslint-disable-next-line react-hooks/incompatible-library -- opted out above
  const table = useReactTable({
    data: rows,
    columns,
    state: { sorting, columnVisibility: { site: showSite } },
    onSortingChange: setSorting,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
  })
  return (
    <SortableTable
      table={table}
      className="argus-config-table"
      empty="No incidents here."
      muted={(r) => r.state === "Closed"}
    />
  )
}
