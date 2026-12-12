import { EmptyState } from "@/components/DashboardPage"

export function NotAdmin() {
  return (
    <EmptyState title="Users">
      Your account can&apos;t manage users. Ask an admin for the admin role.
    </EmptyState>
  )
}
