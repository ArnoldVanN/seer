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
import { SortableTable } from "@/components/SortableTable"
import { Badge } from "@/components/ui/badge"

export type UserRow = {
  subject: string
  href: string
  name: string
  // Email or username, when it differs from the name.
  contact: string
  method: string
  role: string
  blocked: boolean
  activeSessions: number
  lastSignIn: string
  // ISO, for sorting.
  lastSignInAt: string
}

const columns: ColumnDef<UserRow>[] = [
  {
    accessorKey: "name",
    header: "User",
    cell: ({ row: { original: r } }) => (
      <Link href={r.href} className="font-medium hover:underline">
        {r.name || r.subject}
        {r.contact && <span className="ml-2 text-xs font-normal text-muted-foreground">{r.contact}</span>}
      </Link>
    ),
  },
  { accessorKey: "method", header: "Signs in with" },
  { accessorKey: "role", header: "Role" },
  {
    accessorKey: "activeSessions",
    header: "Sessions",
    cell: ({ row: { original: r } }) =>
      r.blocked ? (
        <Badge variant="destructive">Blocked</Badge>
      ) : (
        <span className="tabular-nums">{r.activeSessions}</span>
      ),
  },
  {
    accessorKey: "lastSignInAt",
    header: "Last sign-in",
    cell: ({ row: { original: r } }) => <span className="tabular-nums">{r.lastSignIn}</span>,
  },
]

export function UserTable({ rows }: { rows: UserRow[] }) {
  "use no memo"
  const [sorting, setSorting] = useState<SortingState>([{ id: "lastSignInAt", desc: true }])

  // eslint-disable-next-line react-hooks/incompatible-library -- opted out above
  const table = useReactTable({
    data: rows,
    columns,
    state: { sorting },
    onSortingChange: setSorting,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
  })

  return (
    <SortableTable
      table={table}
      className="argus-users-table"
      empty="No one has signed in yet."
      muted={(r) => r.blocked}
    />
  )
}
