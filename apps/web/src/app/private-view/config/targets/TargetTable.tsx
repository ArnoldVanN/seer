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

export type TargetRow = {
  key: string
  href: string
  type: string
  sendsTo: string
  site: string
  origin: RowOrigin
}

const columns: ColumnDef<TargetRow>[] = [
  {
    accessorKey: "key",
    header: "Target",
    cell: ({ row: { original: r } }) => (
      <Link href={r.href} className="font-medium hover:underline">
        {r.key}
      </Link>
    ),
  },
  { accessorKey: "type", header: "Type" },
  {
    accessorKey: "sendsTo",
    header: "Sends to",
    cell: ({ getValue }) => <span className="text-xs whitespace-normal">{getValue<string>()}</span>,
  },
  {
    accessorKey: "site",
    header: "Site",
    cell: ({ getValue }) => getValue<string>() || <span className="text-muted-foreground">every site</span>,
  },
  originColumn<TargetRow>(),
]

export function TargetTable({ rows }: { rows: TargetRow[] }) {
  "use no memo"
  const [sorting, setSorting] = useState<SortingState>([{ id: "key", desc: false }])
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
      <SortableTable table={table} className="argus-config-table" empty="No alert targets here." />
    </div>
  )
}
