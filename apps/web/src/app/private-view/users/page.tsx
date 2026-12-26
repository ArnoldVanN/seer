import { timestampDate } from "@bufbuild/protobuf/wkt"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { formatInstant } from "@/components/format"
import { userClient } from "@/lib/api"
import { roleLabel } from "@/lib/roles"
import { requireAdmin, signInMethod, userHref, usersBase } from "@/lib/user-admin"
import { NotAdmin } from "./NotAdmin"
import { UserTable } from "./UserTable"

export default function Page() {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <Users />
    </Suspense>
  )
}

async function Users() {
  const base = usersBase()
  const viewer = await requireAdmin(base)
  if (!viewer) return <NotAdmin />
  const { users } = await userClient(viewer).listUsers({})

  return (
    <div className="argus-users grid gap-6">
      <div>
        <h1 className="text-2xl font-semibold">Users</h1>
        <p className="text-sm text-muted-foreground">
          Everyone who has signed in. Editors use the config editor, and admins also manage users.
        </p>
      </div>
      <UserTable
        rows={users.map((u) => {
          const lastSignInAt = u.lastSignInAt ? timestampDate(u.lastSignInAt).toISOString() : ""
          return {
            subject: u.subject,
            href: userHref(base, u.subject),
            name: u.name,
            contact: [u.email, u.username].find((c) => c && c !== u.name) ?? "",
            method: signInMethod(u.subject),
            role: roleLabel(u.role),
            blocked: u.blocked,
            activeSessions: u.activeSessions,
            lastSignIn: lastSignInAt ? formatInstant(lastSignInAt) : "",
            lastSignInAt,
          }
        })}
      />
    </div>
  )
}
