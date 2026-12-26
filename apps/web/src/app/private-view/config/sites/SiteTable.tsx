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

export type SiteRow = {
  key: string
  href: string
  hosts: string[]
  access: "Public" | "Private"
  origin: RowOrigin
}

const columns: ColumnDef<SiteRow>[] = [
  {
    accessorKey: "key",
    header: "Site",
    cell: ({ row: { original: r } }) => (
      <Link href={r.href} className="font-medium hover:underline">
        {r.key}
      </Link>
    ),
  },
  {
    id: "hosts",
    accessorFn: (r) => r.hosts.join(", "),
    header: "Hosts",
    // Only the config file's first site may omit hosts. It also answers
    // every hostname no site lists, so a config site without hosts is that
    // site.
    cell: ({ getValue, row: { original: r } }) =>
      getValue<string>() || (
        <span className="text-muted-foreground">{r.origin === "config" ? "every hostname no site lists" : "none"}</span>
      ),
  },
  { accessorKey: "access", header: "Access" },
  originColumn<SiteRow>(),
]

export function SiteTable({ rows }: { rows: SiteRow[] }) {
  "use no memo"
  const [sorting, setSorting] = useState<SortingState>([
    { id: "origin", desc: false },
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
        empty="No sites here."
        muted={(r) => r.origin === "config"}
      />
    </div>
  )
}
