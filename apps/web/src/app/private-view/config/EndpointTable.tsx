"use client"

import {
  type ColumnDef,
  flexRender,
  getCoreRowModel,
  getFilteredRowModel,
  getSortedRowModel,
  type SortingState,
  useReactTable,
} from "@tanstack/react-table"
import { ArrowDownIcon, ArrowUpDownIcon, ArrowUpIcon, FileTextIcon, PencilIcon } from "lucide-react"
import Link from "next/link"
import { useMemo, useState } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"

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

type Origin = "all" | "editor" | "config"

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
  {
    accessorKey: "editable",
    header: "Defined in",
    filterFn: (row, _, value: Origin) => value === "all" || row.original.editable === (value === "editor"),
    cell: ({ getValue }) =>
      getValue<boolean>() ? (
        <Badge>
          <PencilIcon data-icon="inline-start" />
          Editor
        </Badge>
      ) : (
        <Badge variant="outline" className="text-muted-foreground">
          <FileTextIcon data-icon="inline-start" />
          Config file
        </Badge>
      ),
  },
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

  const editable = rows.filter((r) => r.editable).length
  const counts = { all: rows.length, editor: editable, config: rows.length - editable }

  return (
    <div className="grid gap-3">
      <ToggleGroup
        type="single"
        size="sm"
        variant="outline"
        value={origin}
        onValueChange={(v) => v && setOrigin(v as Origin)}
        aria-label="Defined in"
      >
        <ToggleGroupItem value="all">All ({counts.all})</ToggleGroupItem>
        <ToggleGroupItem value="editor">Editor ({counts.editor})</ToggleGroupItem>
        <ToggleGroupItem value="config">Config file ({counts.config})</ToggleGroupItem>
      </ToggleGroup>
      <Table className="seer-config-table">
        <TableHeader>
          {table.getHeaderGroups().map((hg) => (
            <TableRow key={hg.id}>
              {hg.headers.map((h) => {
                const sorted = h.column.getIsSorted()
                const Icon = sorted === "asc" ? ArrowUpIcon : sorted === "desc" ? ArrowDownIcon : ArrowUpDownIcon
                return (
                  <TableHead key={h.id}>
                    <Button variant="ghost" size="sm" className="-ml-2.5" onClick={h.column.getToggleSortingHandler()}>
                      {flexRender(h.column.columnDef.header, h.getContext())}
                      <Icon className={sorted ? undefined : "text-muted-foreground/60"} />
                    </Button>
                  </TableHead>
                )
              })}
            </TableRow>
          ))}
        </TableHeader>
        <TableBody>
          {table.getRowModel().rows.length === 0 ? (
            <TableRow>
              <TableCell colSpan={columns.length} className="py-8 text-center text-muted-foreground">
                No endpoints here.
              </TableCell>
            </TableRow>
          ) : (
            table.getRowModel().rows.map((row) => (
              <TableRow key={row.id} className={row.original.editable ? undefined : "text-muted-foreground"}>
                {row.getVisibleCells().map((cell) => (
                  <TableCell key={cell.id}>{flexRender(cell.column.columnDef.cell, cell.getContext())}</TableCell>
                ))}
              </TableRow>
            ))
          )}
        </TableBody>
      </Table>
    </div>
  )
}
