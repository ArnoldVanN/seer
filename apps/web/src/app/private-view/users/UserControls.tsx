"use client"

import { useActionState, useState } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Field, FieldLabel } from "@/components/ui/field"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Role, ROLE_OPTIONS, roleLabel } from "@/lib/roles"
import { revokeUserSessions, setUserBlocked, setUserRole, type UserActionState } from "./actions"

type Props = {
  subject: string
  role: Role
  blocked: boolean
  activeSessions: number
  // Why the role and block controls are disabled, when they are.
  locked?: string
}

export function UserControls({ subject, role, blocked, activeSessions, locked }: Props) {
  return (
    <div className="argus-user-controls grid gap-6">
      {locked && (
        <Alert>
          <AlertDescription>{locked}</AlertDescription>
        </Alert>
      )}
      <RoleForm subject={subject} role={role} disabled={Boolean(locked)} />
      <ActionForm
        action={setUserBlocked}
        subject={subject}
        fields={{ blocked: String(!blocked) }}
        title={blocked ? "Blocked" : "Access"}
        description={
          blocked
            ? "This user can't sign in until they're unblocked."
            : "Blocking signs this user out everywhere and refuses their sign-ins until they're unblocked."
        }
        label={blocked ? "Unblock" : "Block"}
        destructive={!blocked}
        disabled={Boolean(locked)}
      />
      <ActionForm
        action={revokeUserSessions}
        subject={subject}
        title="Sessions"
        description={`${activeSessions} active. Signing out everywhere revokes them all. The user can sign in again.`}
        label="Sign out everywhere"
        disabled={activeSessions === 0}
      />
    </div>
  )
}

function RoleForm({ subject, role, disabled }: { subject: string; role: Role; disabled: boolean }) {
  const [state, action, pending] = useActionState<UserActionState, FormData>(setUserRole, {})
  const [picked, setPicked] = useState(String(role))
  return (
    <form action={action} className="grid gap-3">
      <input type="hidden" name="subject" value={subject} />
      <Field>
        <FieldLabel htmlFor="role">Role</FieldLabel>
        <Select name="role" value={picked} onValueChange={setPicked} disabled={disabled || pending}>
          <SelectTrigger id="role" className="w-full sm:w-80">
            {/* Only the label in the trigger, not the description. */}
            <SelectValue>{roleLabel(Number(picked) as Role)}</SelectValue>
          </SelectTrigger>
          <SelectContent>
            {ROLE_OPTIONS.map((o) => (
              <SelectItem key={o.value} value={String(o.value)}>
                <div className="grid">
                  <span>{o.label}</span>
                  <span className="text-xs text-muted-foreground">{o.description}</span>
                </div>
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      <Feedback state={state} />
      <div>
        <Button type="submit" className="argus-button" disabled={disabled || pending || picked === String(role)}>
          {pending ? "Saving…" : "Save role"}
        </Button>
      </div>
    </form>
  )
}

function ActionForm({
  action,
  subject,
  fields = {},
  title,
  description,
  label,
  destructive,
  disabled,
}: {
  action: (state: UserActionState, form: FormData) => Promise<UserActionState>
  subject: string
  fields?: Record<string, string>
  title: string
  description: string
  label: string
  destructive?: boolean
  disabled: boolean
}) {
  const [state, run, pending] = useActionState<UserActionState, FormData>(action, {})
  return (
    <form action={run} className="grid gap-3">
      <input type="hidden" name="subject" value={subject} />
      {Object.entries(fields).map(([name, value]) => (
        <input key={name} type="hidden" name={name} value={value} />
      ))}
      <div>
        <h2 className="text-sm font-medium">{title}</h2>
        <p className="text-sm text-muted-foreground">{description}</p>
      </div>
      <Feedback state={state} />
      <div>
        <Button type="submit" variant={destructive ? "destructive" : "outline"} disabled={disabled || pending}>
          {label}
        </Button>
      </div>
    </form>
  )
}

function Feedback({ state }: { state: UserActionState }) {
  if (!state.error) return null
  return (
    <Alert variant="destructive">
      <AlertDescription>{state.error}</AlertDescription>
    </Alert>
  )
}
