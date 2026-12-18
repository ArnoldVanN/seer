"use client"

import type { ColumnDef } from "@tanstack/react-table"
import { FileTextIcon, GitBranchIcon, PencilIcon } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import type { RowOrigin } from "@/lib/row-origin"

export type Origin = "all" | RowOrigin

const LABELS: Record<RowOrigin, string> = { editor: "Editor", repo: "Repository", config: "Config file" }

// Sorted ascending, the rows the editor can change come first.
const RANK: Record<RowOrigin, number> = { editor: 0, repo: 1, config: 2 }

export function originColumn<T extends { origin: RowOrigin }>(): ColumnDef<T> {
  return {
    accessorKey: "origin",
    header: "Defined in",
    filterFn: (row, _, value: Origin) => value === "all" || row.original.origin === value,
    sortingFn: (a, b) => RANK[a.original.origin] - RANK[b.original.origin],
    cell: ({ getValue }) => {
      const origin = getValue<RowOrigin>()
      if (origin === "editor") {
        return (
          <Badge>
            <PencilIcon data-icon="inline-start" />
            {LABELS.editor}
          </Badge>
        )
      }
      if (origin === "repo") {
        return (
          <Badge variant="secondary">
            <GitBranchIcon data-icon="inline-start" />
            {LABELS.repo}
          </Badge>
        )
      }
      return (
        <Badge variant="outline" className="text-muted-foreground">
          <FileTextIcon data-icon="inline-start" />
          {LABELS.config}
        </Badge>
      )
    },
  }
}

// The repository filter is shown only when a row is defined there.
export function OriginFilter({
  value,
  onChange,
  rows,
}: {
  value: Origin
  onChange: (o: Origin) => void
  rows: { origin: RowOrigin }[]
}) {
  const count = (o: RowOrigin) => rows.filter((r) => r.origin === o).length
  const origins = (["editor", "repo", "config"] as const).filter((o) => o !== "repo" || count(o) > 0)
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
      {origins.map((o) => (
        <ToggleGroupItem key={o} value={o}>
          {LABELS[o]} ({count(o)})
        </ToggleGroupItem>
      ))}
    </ToggleGroup>
  )
}
