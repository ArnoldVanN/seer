import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt"
import { Code, ConnectError } from "@connectrpc/connect"
import Link from "next/link"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { EDGES } from "@/components/table-edges"
import { formatInstant } from "@/components/format"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { userClient } from "@/lib/api"
import { requireAdmin, signInMethod, userHref, usersBase } from "@/lib/user-admin"
import type { Change } from "../actions"
import { NotAdmin } from "../NotAdmin"
import { UserControls } from "../UserControls"

export default function Page(props: PageProps<"/private-view/users/[subject]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <UserPage {...props} />
    </Suspense>
  )
}

const CHANGED: Record<Change, string> = {
  role: "Role saved.",
  blocked: "Blocked and signed out everywhere.",
  unblocked: "Unblocked. They can sign in again.",
  "signed-out": "Signed out everywhere.",
}

const at = (t: Timestamp | undefined) => (t ? formatInstant(timestampDate(t).toISOString()) : "")

async function UserPage({ params, searchParams }: PageProps<"/private-view/users/[subject]">) {
  // Next passes the segment still URL-encoded, and subjects contain ":".
  const subject = decodeURIComponent((await params).subject)
  const base = usersBase()
  const viewer = await requireAdmin(userHref(base, subject))
  if (!viewer) return <NotAdmin />
  const { user, sessions } = await userClient(viewer)
    .getUser({ subject })
    .catch((err) => {
      if (err instanceof ConnectError && err.code === Code.NotFound) notFound()
      throw err
    })
  if (!user) notFound()
  const changed = (await searchParams).changed
  const notice = typeof changed === "string" ? CHANGED[changed as Change] : undefined
  const locked = subject.startsWith("admin:")
    ? "The admin login always has the admin role and can't be blocked."
    : subject === viewer.sub
      ? "This is your account. Another admin has to change your role or block you."
      : undefined

  return (
    <div className="argus-user grid max-w-4xl gap-6">
      <div>
        <Link href={base} className="text-sm text-muted-foreground hover:underline">
          Users
        </Link>
        <h1 className="text-2xl font-semibold">{user.name || user.subject}</h1>
        <dl className="mt-2 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm">
          <dt className="text-muted-foreground">Signs in with</dt>
          <dd>{signInMethod(user.subject)}</dd>
          {user.email && (
            <>
              <dt className="text-muted-foreground">Email</dt>
              <dd>{user.email}</dd>
            </>
          )}
          {user.username && (
            <>
              <dt className="text-muted-foreground">Username</dt>
              <dd>{user.username}</dd>
            </>
          )}
          <dt className="text-muted-foreground">Subject</dt>
          <dd className="font-mono text-xs leading-5 break-all">{user.subject}</dd>
          <dt className="text-muted-foreground">First sign-in</dt>
          <dd className="tabular-nums">{at(user.firstSignInAt)}</dd>
          <dt className="text-muted-foreground">Last sign-in</dt>
          <dd className="tabular-nums">{at(user.lastSignInAt)}</dd>
        </dl>
      </div>
      {notice && (
        <Alert>
          <AlertDescription>{notice}</AlertDescription>
        </Alert>
      )}
      {user.blocked && sessions.length > 0 && (
        <Alert variant="destructive">
          <AlertDescription>
            This user is blocked, but signing out their sessions failed, so they still have access. Sign out everywhere
            to revoke them.
          </AlertDescription>
        </Alert>
      )}
      <UserControls
        subject={user.subject}
        role={user.role}
        blocked={user.blocked}
        activeSessions={sessions.length}
        locked={locked}
      />
      {sessions.length > 0 && (
        <Table className="argus-user-sessions">
          <TableHeader>
            <TableRow>
              <TableHead className={EDGES}>Signed in</TableHead>
              <TableHead className={EDGES}>Last seen</TableHead>
              <TableHead className={EDGES}>Expires</TableHead>
              <TableHead className={EDGES}>IP</TableHead>
              <TableHead className={EDGES}>Browser</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {sessions.map((s, i) => (
              <TableRow key={i}>
                <TableCell className={`${EDGES} tabular-nums`}>{at(s.createdAt)}</TableCell>
                <TableCell className={`${EDGES} tabular-nums`}>{at(s.lastSeenAt)}</TableCell>
                <TableCell className={`${EDGES} tabular-nums`}>{at(s.expiresAt)}</TableCell>
                <TableCell className={`${EDGES} font-mono text-xs`}>{s.ip}</TableCell>
                <TableCell className={`${EDGES} text-xs`} title={s.userAgent}>
                  <span className="block max-w-48 truncate">{s.userAgent}</span>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </div>
  )
}
