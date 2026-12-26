import { connection } from "next/server"
import { Suspense } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { currentSite } from "@/lib/data"
import { TokenForm } from "../TokenForm"

export default function Page(props: PageProps<"/subscribe/unsubscribe">) {
  return (
    <Suspense>
      <Content {...props} />
    </Suspense>
  )
}

async function Content({ searchParams }: PageProps<"/subscribe/unsubscribe">) {
  await connection()
  const { token } = await searchParams
  const site = await currentSite()
  return (
    <Card className="argus-subscribe-unsubscribe mx-auto mt-12 max-w-sm">
      <CardHeader>
        <CardTitle className="text-xl">Unsubscribe</CardTitle>
        <CardDescription>Stop email updates about incidents on {site.title}.</CardDescription>
      </CardHeader>
      <CardContent>
        {typeof token === "string" && token ? (
          <TokenForm kind="unsubscribe" token={token} />
        ) : (
          <Alert variant="destructive">
            <AlertDescription>The link is incomplete. Open the whole link from the email.</AlertDescription>
          </Alert>
        )}
      </CardContent>
    </Card>
  )
}
