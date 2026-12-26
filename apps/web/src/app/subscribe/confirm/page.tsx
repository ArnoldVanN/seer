import { connection } from "next/server"
import { Suspense } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { currentSite } from "@/lib/data"
import { TokenForm } from "../TokenForm"

export default function Page(props: PageProps<"/subscribe/confirm">) {
  return (
    <Suspense>
      <Content {...props} />
    </Suspense>
  )
}

async function Content({ searchParams }: PageProps<"/subscribe/confirm">) {
  await connection()
  const { token } = await searchParams
  const site = await currentSite()
  return (
    <Card className="argus-subscribe-confirm mx-auto mt-12 max-w-sm">
      <CardHeader>
        <CardTitle className="text-xl">Confirm your subscription</CardTitle>
        <CardDescription>Confirm that you want email updates about incidents on {site.title}.</CardDescription>
      </CardHeader>
      <CardContent>
        {typeof token === "string" && token ? (
          <TokenForm kind="confirm" token={token} />
        ) : (
          <Alert variant="destructive">
            <AlertDescription>The link is incomplete. Open the whole link from the email.</AlertDescription>
          </Alert>
        )}
      </CardContent>
    </Card>
  )
}
