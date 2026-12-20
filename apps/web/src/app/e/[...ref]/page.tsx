import { connection } from "next/server"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { EndpointDetail } from "@/components/EndpointDetail"
import { getPublicEndpoint } from "@/lib/data"
import { DEFAULT_RANGE, parseRange } from "@/lib/types"
import { refFromSegments } from "@/lib/refs"

export default function Page(props: PageProps<"/e/[...ref]">) {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <PublicEndpoint {...props} />
    </Suspense>
  )
}

async function PublicEndpoint({ params, searchParams }: PageProps<"/e/[...ref]">) {
  await connection()
  const key = refFromSegments((await params).ref)
  const range = parseRange((await searchParams).range) ?? DEFAULT_RANGE
  const { endpoint, recent, maintenance, incidents, asOf } = await getPublicEndpoint(key, range)
  return (
    <EndpointDetail
      endpoint={endpoint}
      recent={recent}
      maintenance={maintenance}
      incidents={incidents}
      linkBase=""
      asOf={asOf}
      range={range}
      backHref="/"
      pagePath={`/e/${key}`}
    />
  )
}
