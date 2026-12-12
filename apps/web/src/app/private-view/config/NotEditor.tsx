import { EmptyState } from "@/components/DashboardPage"

export function NotEditor() {
  return (
    <EmptyState title="Config editor">
      Your account can&apos;t edit config. Only the admin login can, for now.
    </EmptyState>
  )
}
