import { timestampDate } from "@bufbuild/protobuf/wkt"
import Link from "next/link"
import { Suspense } from "react"
import { DashboardSkeleton, EmptyState } from "@/components/DashboardPage"
import { formatInstant } from "@/components/format"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { adminClient, subscriberClient } from "@/lib/api"
import { configBase, requireEditor, sitesHref, subscribersHref } from "@/lib/editor"
import { ConfigNav } from "../ConfigNav"
import { NotEditor } from "../NotEditor"
import { DeleteSubscriber } from "./DeleteSubscriber"

export default function Page(props: PageProps<"/private-view/config/subscribers">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <Subscribers {...props} />
    </Suspense>
  )
}

const PAGE_SIZE = 100

async function Subscribers({ searchParams }: PageProps<"/private-view/config/subscribers">) {
  const base = configBase()
  const viewer = await requireEditor(subscribersHref(base))
  if (!viewer) return <NotEditor />
  const q = await searchParams
  const { sites } = await adminClient(viewer).listSites({})
  const site = typeof q.site === "string" && sites.some((s) => s.key === q.site) ? q.site : (sites[0]?.key ?? "")
  const pageToken = typeof q.page === "string" ? q.page : ""
  const { subscribers, nextPageToken, confirmed } = site
    ? await subscriberClient(viewer).listSubscribers({ site, pageSize: PAGE_SIZE, pageToken })
    : { subscribers: [], nextPageToken: "", confirmed: BigInt(0) }
  const siteHref = (key: string) => `${subscribersHref(base)}?site=${encodeURIComponent(key)}`

  return (
    <div className="argus-config grid gap-6">
      <ConfigNav base={base} active="subscribers" />
      <div>
        <h1 className="text-2xl font-semibold">Subscribers</h1>
        <p className="text-sm text-muted-foreground">
          Email addresses that get a site&apos;s incident updates. Visitors subscribe on the site&apos;s Subscribe page
          once{" "}
          <Link href={sitesHref(base)} className="underline">
            its settings
          </Link>{" "}
          enable email subscribers. Unconfirmed addresses get no updates and are removed after a week.
        </p>
      </div>
      {sites.length > 1 && (
        <nav className="flex flex-wrap gap-2" aria-label="Sites">
          {sites.map((s) => (
            <Button key={s.key} asChild size="sm" variant={s.key === site ? "default" : "outline"}>
              <Link href={siteHref(s.key)} aria-current={s.key === site ? "page" : undefined}>
                {s.key}
              </Link>
            </Button>
          ))}
        </nav>
      )}
      {subscribers.length === 0 ? (
        <EmptyState>{pageToken ? "No more subscribers." : "No subscribers."}</EmptyState>
      ) : (
        <>
          <p className="text-sm text-muted-foreground">
            {String(confirmed)} confirmed {confirmed === BigInt(1) ? "subscriber" : "subscribers"} on {site}.
          </p>
          <Table className="argus-config-table">
            <TableHeader>
              <TableRow>
                <TableHead>Email</TableHead>
                <TableHead>State</TableHead>
                <TableHead>Subscribed</TableHead>
                <TableHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {subscribers.map((s) => (
                <TableRow key={String(s.id)}>
                  <TableCell className="font-medium wrap-anywhere">{s.email}</TableCell>
                  <TableCell>
                    {s.confirmedAt ? <Badge>Confirmed</Badge> : <Badge variant="outline">Unconfirmed</Badge>}
                  </TableCell>
                  <TableCell className="text-xs tabular-nums">
                    {s.createdAt && formatInstant(timestampDate(s.createdAt).toISOString())}
                  </TableCell>
                  <TableCell className="text-right">
                    <DeleteSubscriber id={String(s.id)} email={s.email} />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </>
      )}
      {(nextPageToken || pageToken) && (
        <nav className="flex gap-2" aria-label="Pages">
          {pageToken && (
            <Button asChild variant="outline" size="sm">
              <Link href={siteHref(site)}>Newest</Link>
            </Button>
          )}
          {nextPageToken && (
            <Button asChild variant="outline" size="sm">
              <Link href={`${siteHref(site)}&page=${encodeURIComponent(nextPageToken)}`}>Older</Link>
            </Button>
          )}
        </nav>
      )}
    </div>
  )
}
