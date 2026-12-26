import Link from "next/link"
import { Suspense } from "react"
import { DashboardSkeleton, EmptyState } from "@/components/DashboardPage"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { adminClient } from "@/lib/api"
import { configBase, newTemplateHref, requireEditor, templateHref, templatesHref } from "@/lib/editor"
import { ENDPOINT_TYPES } from "@/lib/endpoint-form"
import { ConfigNav } from "../ConfigNav"
import { NotEditor } from "../NotEditor"

export default function Page(props: PageProps<"/private-view/config/templates">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <Templates {...props} />
    </Suspense>
  )
}

async function Templates({ searchParams }: PageProps<"/private-view/config/templates">) {
  const base = configBase()
  const viewer = await requireEditor(templatesHref(base))
  if (!viewer) return <NotEditor />
  const { templates } = await adminClient(viewer).listCheckTemplates({})
  const notice = noticeFor(await searchParams)

  return (
    <div className="argus-config grid gap-6">
      <ConfigNav base={base} active="templates" />
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold">Check templates</h1>
          <p className="text-sm text-muted-foreground">
            Check settings a new endpoint can start from. Creating an endpoint copies the template, so editing a
            template changes only endpoints created after the edit.
          </p>
        </div>
        <Button asChild className="argus-button">
          <Link href={newTemplateHref(base)}>New template</Link>
        </Button>
      </div>
      {notice && (
        <Alert>
          <AlertDescription>{notice}</AlertDescription>
        </Alert>
      )}
      {templates.length === 0 ? (
        <EmptyState>No check templates. New endpoints start from the endpoint form&apos;s defaults.</EmptyState>
      ) : (
        <Table className="argus-config-table">
          <TableHeader>
            <TableRow>
              <TableHead>Template</TableHead>
              <TableHead>Type</TableHead>
              <TableHead>Checks</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {templates.map((t) => (
              <TableRow key={t.key}>
                <TableCell className="min-w-48 whitespace-normal wrap-anywhere">
                  <Link href={templateHref(base, t.key)} className="font-medium hover:underline">
                    {t.name || t.key}
                  </Link>
                  {t.name && t.name !== t.key && <span className="ml-2 text-xs text-muted-foreground">{t.key}</span>}
                  {t.description && (
                    <p className="max-w-xl text-xs whitespace-normal text-muted-foreground">{t.description}</p>
                  )}
                </TableCell>
                <TableCell>
                  {ENDPOINT_TYPES.find((o) => o.value === t.endpoint?.type)?.label ?? t.endpoint?.type}
                </TableCell>
                <TableCell className="text-xs whitespace-normal">
                  {t.endpoint?.type === "push" ? (
                    <span className="text-muted-foreground">A ping every interval</span>
                  ) : (
                    <span className="font-mono">{t.endpoint?.conditions.join(", ")}</span>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </div>
  )
}

function noticeFor(q: Record<string, string | string[] | undefined>): string | null {
  const one = (v: string | string[] | undefined) => (typeof v === "string" ? v : null)
  const saved = one(q.saved)
  if (saved) return `Saved ${saved}. New endpoints created from it get the change.`
  const deleted = one(q.deleted)
  if (deleted) return `Deleted ${deleted}. Endpoints created from it keep their settings.`
  return null
}
