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
import type { RowOrigin } from "@/lib/row-origin"
import { type Origin, OriginFilter, originColumn } from "../origin"

export type DashboardRow = {
  key: string
  href: string
  title: string
  site: string
  visibility: "Public" | "Private"
  unlisted: boolean
  origin: RowOrigin
}

const columns: ColumnDef<DashboardRow>[] = [
  {
    id: "title",
    accessorFn: (r) => r.title || r.key,
    header: "Dashboard",
    cell: ({ row: { original: r } }) => (
      <Link href={r.href} className="line-clamp-2 min-w-48 font-medium whitespace-normal wrap-anywhere hover:underline">
        {r.title || r.key}
        {r.title && r.title !== r.key && (
          <span className="ml-2 text-xs font-normal text-muted-foreground">{r.key}</span>
        )}
      </Link>
    ),
  },
  {
    accessorKey: "site",
    header: "Site",
    cell: ({ getValue }) => getValue<string>() || <span className="text-muted-foreground">top level</span>,
  },
  {
    accessorKey: "visibility",
    header: "Visibility",
    cell: ({ row: { original: r } }) => (
      <>
        {r.visibility}
        {r.unlisted && <span className="ml-2 text-xs text-muted-foreground">unlisted</span>}
      </>
    ),
  },
  originColumn<DashboardRow>(),
]

export function DashboardTable({ rows }: { rows: DashboardRow[] }) {
  "use no memo"
  const [sorting, setSorting] = useState<SortingState>([
    { id: "origin", desc: false },
    { id: "title", desc: false },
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
        empty="No dashboards here."
        muted={(r) => r.origin === "config"}
      />
    </div>
  )
}
