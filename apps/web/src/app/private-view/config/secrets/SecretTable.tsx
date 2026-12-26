"use client"

import {
  type ColumnDef,
  getCoreRowModel,
  getSortedRowModel,
  type SortingState,
  useReactTable,
} from "@tanstack/react-table"
import Link from "next/link"
import { useRouter } from "next/navigation"
import { useState, useTransition } from "react"
import { SortableTable } from "@/components/SortableTable"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { secretScope } from "@/lib/secret-form"
import { deleteSecret } from "./actions"
import { SecretDialog } from "./SecretDialog"

export type SecretRow = {
  name: string
  site: string
  updated: string
  usedBy: { label: string; href: string }[]
}

const columns: ColumnDef<SecretRow>[] = [
  {
    accessorKey: "name",
    header: "Secret",
    cell: ({ getValue }) => <span className="font-mono font-medium">{getValue<string>()}</span>,
  },
  {
    accessorKey: "site",
    header: "Scope",
    cell: ({ getValue }) => secretScope(getValue<string>()),
  },
  {
    id: "usedBy",
    accessorFn: (r) => r.usedBy.length,
    header: "Used by",
    cell: ({ row: { original: r } }) =>
      r.usedBy.length ? (
        <span className="text-xs whitespace-normal">
          {r.usedBy.map((u, i) => (
            <span key={u.href}>
              {i > 0 && ", "}
              <Link href={u.href} className="hover:underline">
                {u.label}
              </Link>
            </span>
          ))}
        </span>
      ) : (
        <span className="text-muted-foreground">nothing</span>
      ),
  },
  { accessorKey: "updated", header: "Updated" },
  {
    id: "actions",
    header: "",
    enableSorting: false,
    cell: ({ row: { original: r } }) => <RowActions row={r} />,
  },
]

export function SecretTable({ rows }: { rows: SecretRow[] }) {
  "use no memo"
  const [sorting, setSorting] = useState<SortingState>([{ id: "name", desc: false }])

  // eslint-disable-next-line react-hooks/incompatible-library -- opted out above
  const table = useReactTable({
    data: rows,
    columns,
    state: { sorting },
    onSortingChange: setSorting,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
  })

  return <SortableTable table={table} className="argus-config-table" empty="No secrets." />
}

function RowActions({ row }: { row: SecretRow }) {
  const [replacing, setReplacing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  return (
    <div className="flex justify-end gap-2">
      <Button variant="outline" size="sm" onClick={() => setReplacing(true)}>
        Replace value
      </Button>
      <Button variant="outline" size="sm" onClick={() => setDeleting(true)}>
        Delete
      </Button>
      <SecretDialog open={replacing} onOpenChange={setReplacing} replace={{ site: row.site, name: row.name }} />
      <DeleteDialog row={row} open={deleting} onOpenChange={setDeleting} />
    </div>
  )
}

function DeleteDialog({
  row,
  open,
  onOpenChange,
}: {
  row: SecretRow
  open: boolean
  onOpenChange: (o: boolean) => void
}) {
  const router = useRouter()
  const [pending, startTransition] = useTransition()
  const [error, setError] = useState<string>()
  const remove = () =>
    startTransition(async () => {
      setError(undefined)
      const res = await deleteSecret(row.site, row.name)
      if (res.error) return setError(res.error)
      onOpenChange(false)
      router.refresh()
    })
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Delete {row.name}</DialogTitle>
          <DialogDescription>
            The value is deleted for good. Argus refuses while a definition in the {secretScope(row.site)} scope
            references it.
          </DialogDescription>
        </DialogHeader>
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        <DialogFooter>
          <DialogClose asChild>
            <Button type="button" variant="outline">
              Cancel
            </Button>
          </DialogClose>
          <Button variant="destructive" disabled={pending} onClick={remove}>
            {pending ? "Deleting…" : "Delete secret"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
