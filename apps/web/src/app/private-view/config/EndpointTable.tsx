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
import { type Origin, OriginFilter, originColumn } from "./origin"

export type EndpointRow = {
  key: string
  href: string
  name: string
  group: string
  site: string
  type: string
  editable: boolean
  state: "Active" | "Paused" | "Disabled"
}

const columns: ColumnDef<EndpointRow>[] = [
  {
    id: "name",
    accessorFn: (r) => r.name || r.key,
    header: "Endpoint",
    cell: ({ row: { original: r } }) => (
      <Link href={r.href} className="font-medium hover:underline">
        {r.name || r.key}
        {r.name && r.name !== r.key && <span className="ml-2 text-xs font-normal text-muted-foreground">{r.key}</span>}
      </Link>
    ),
  },
  { accessorKey: "group", header: "Group" },
  {
    accessorKey: "site",
    header: "Site",
    cell: ({ getValue }) => getValue<string>() || <span className="text-muted-foreground">top level</span>,
  },
  { accessorKey: "type", header: "Type" },
  originColumn<EndpointRow>(),
  {
    accessorKey: "state",
    header: "State",
    cell: ({ getValue }) => {
      const s = getValue<string>()
      return <span className={s === "Active" ? undefined : "text-muted-foreground"}>{s}</span>
    },
  },
]

export function EndpointTable({ rows }: { rows: EndpointRow[] }) {
  "use no memo"
  // Editable endpoints first, since those are what the editor is for.
  const [sorting, setSorting] = useState<SortingState>([
    { id: "editable", desc: true },
    { id: "name", desc: false },
  ])
  const [origin, setOrigin] = useState<Origin>("all")
  const columnFilters = useMemo(() => [{ id: "editable", value: origin }], [origin])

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
      <SortableTable table={table} className="seer-config-table" empty="No endpoints here." muted={(r) => !r.editable} />
    </div>
  )
}
