"use client"

import type { ColumnDef } from "@tanstack/react-table"
import { FileTextIcon, PencilIcon } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"

// Where a row is defined. Editable rows were created in the editor or the
// admin API, and the rest are defined in the config file.
export type Origin = "all" | "editor" | "config"

export function originColumn<T extends { editable: boolean }>(): ColumnDef<T> {
  return {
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
  }
}

export function OriginFilter({
  value,
  onChange,
  rows,
}: {
  value: Origin
  onChange: (o: Origin) => void
  rows: { editable: boolean }[]
}) {
  const editable = rows.filter((r) => r.editable).length
  return (
    <ToggleGroup
      type="single"
      size="sm"
      variant="outline"
      value={value}
      onValueChange={(v) => v && onChange(v as Origin)}
      aria-label="Defined in"
    >
      <ToggleGroupItem value="all">All ({rows.length})</ToggleGroupItem>
      <ToggleGroupItem value="editor">Editor ({editable})</ToggleGroupItem>
      <ToggleGroupItem value="config">Config file ({rows.length - editable})</ToggleGroupItem>
    </ToggleGroup>
  )
}
