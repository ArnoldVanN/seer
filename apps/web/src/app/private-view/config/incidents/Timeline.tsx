"use client"

import { useState, useTransition } from "react"
import { formatInstant } from "@/components/format"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { statusField } from "@/lib/incident-form"
import { statusLabel } from "@/lib/incidents"
import { toLocal } from "@/lib/maintenance-form"
import type { IncidentView } from "@/lib/types"
import { deleteUpdate } from "./actions"
import { UpdateForm } from "./UpdateForm"

// The incident's updates, each editable in place.
export function Timeline({ incident: i }: { incident: IncidentView }) {
  const [editing, setEditing] = useState<string | null>(null)
  const [pending, startTransition] = useTransition()
  const [error, setError] = useState<string>()
  const only = i.updates.length === 1

  const remove = (id: string) =>
    startTransition(async () => {
      setError(undefined)
      const res = await deleteUpdate(id)
      if (res.error) setError(res.error)
    })

  return (
    <div className="grid gap-3">
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      <ol className="argus-incident-timeline space-y-5 border-l pl-5">
        {i.updates.map((u) => (
          <li key={u.id} className="argus-incident-update relative" data-status={u.status ?? undefined}>
            <span
              aria-hidden
              className="absolute top-1.5 -left-[1.6rem] size-2.5 rounded-full border-2 border-background bg-muted-foreground"
            />
            {editing === u.id ? (
              <UpdateForm
                kind={i.kind}
                incidentId={i.id}
                id={u.id}
                initial={{
                  status: statusField(u.status),
                  message: u.message,
                  timezone: "UTC",
                  postedAt: toLocal(new Date(u.postedAt), "UTC"),
                  notify: false,
                }}
                onDone={() => setEditing(null)}
              />
            ) : (
              <>
                <div className="flex flex-wrap items-center gap-x-2 text-sm">
                  <span className="argus-incident-status font-medium" data-status={u.status ?? undefined}>
                    {statusLabel(i.kind, u.status)}
                  </span>
                  <time dateTime={u.postedAt} className="text-xs text-muted-foreground tabular-nums">
                    {formatInstant(u.postedAt)}
                  </time>
                  <span className="ml-auto flex gap-1">
                    <Button variant="ghost" size="sm" disabled={pending} onClick={() => setEditing(u.id)}>
                      Edit
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      disabled={pending || only}
                      title={only ? "The only update can't be deleted. Delete the incident instead." : undefined}
                      onClick={() => remove(u.id)}
                    >
                      Delete
                    </Button>
                  </span>
                </div>
                <p className="argus-incident-message mt-1 text-sm whitespace-pre-line wrap-anywhere">{u.message}</p>
              </>
            )}
          </li>
        ))}
      </ol>
    </div>
  )
}
