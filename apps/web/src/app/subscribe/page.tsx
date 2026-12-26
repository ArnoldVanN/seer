import Link from "next/link"
import { connection } from "next/server"
import { Suspense } from "react"
import { DashboardSkeleton } from "@/components/DashboardPage"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { currentSite } from "@/lib/data"
import { FEEDS } from "@/lib/feed"
import { SubscribeForm } from "./SubscribeForm"

export default function Page() {
  return (
    <Suspense fallback={<DashboardSkeleton />}>
      <Subscribe />
    </Suspense>
  )
}

async function Subscribe() {
  await connection()
  const site = await currentSite()
  return (
    <div className="argus-subscribe mx-auto max-w-md space-y-6">
      <div>
        <Link href="/" className="argus-back text-sm text-muted-foreground hover:text-foreground">
          ← Back
        </Link>
        <h1 className="argus-dashboard-title mt-3 text-2xl font-semibold">Subscribe to updates</h1>
        <p className="mt-1 text-sm text-muted-foreground">
          Get the incidents and announcements of {site.title}, with every update posted to them.
        </p>
      </div>
      {site.emailSubscribers && (
        <Card className="argus-subscribe-email">
          <CardHeader>
            <CardTitle>Email</CardTitle>
            <CardDescription>
              You get an email with a link that confirms your address. Every update has a link that unsubscribes it.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <SubscribeForm />
          </CardContent>
        </Card>
      )}
      <Card className="argus-subscribe-feeds">
        <CardHeader>
          <CardTitle>Feeds</CardTitle>
          <CardDescription>Add the incident history to a feed reader.</CardDescription>
        </CardHeader>
        <CardContent className="flex gap-4 text-sm">
          {FEEDS.map((f) => (
            <a key={f.path} href={f.path} className="font-medium hover:underline">
              {f.label}
            </a>
          ))}
        </CardContent>
      </Card>
    </div>
  )
}
