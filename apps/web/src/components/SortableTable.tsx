"use client"

import { flexRender, type Table as TanStackTable } from "@tanstack/react-table"
import { ArrowDownIcon, ArrowUpDownIcon, ArrowUpIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { EDGES } from "@/components/table-edges"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

// Renders a TanStack table whose column headers toggle sorting. Rows for
// which muted returns true are shown greyed out.
export function SortableTable<T>({
  table,
  className,
  empty,
  muted,
}: {
  table: TanStackTable<T>
  className?: string
  empty: string
  muted?: (row: T) => boolean
}) {
  "use no memo"
  const rows = table.getRowModel().rows
  return (
    <Table className={className}>
      <TableHeader>
        {table.getHeaderGroups().map((hg) => (
          <TableRow key={hg.id}>
            {hg.headers.map((h) => {
              const sorted = h.column.getIsSorted()
              const Icon = sorted === "asc" ? ArrowUpIcon : sorted === "desc" ? ArrowDownIcon : ArrowUpDownIcon
              return (
                <TableHead key={h.id} className={EDGES}>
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
        {rows.length === 0 ? (
          <TableRow>
            <TableCell colSpan={table.getAllLeafColumns().length} className="py-8 text-center text-muted-foreground">
              {empty}
            </TableCell>
          </TableRow>
        ) : (
          rows.map((row) => (
            <TableRow key={row.id} className={muted?.(row.original) ? "text-muted-foreground" : undefined}>
              {row.getVisibleCells().map((cell) => (
                <TableCell key={cell.id} className={EDGES}>
                  {flexRender(cell.column.columnDef.cell, cell.getContext())}
                </TableCell>
              ))}
            </TableRow>
          ))
        )}
      </TableBody>
    </Table>
  )
}
