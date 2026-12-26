import type { Metadata } from "next"
import { Geist } from "next/font/google"
import { connection } from "next/server"
import { Suspense } from "react"
import { SiteFooter, SiteFooterFallback } from "@/components/SiteFooter"
import { SiteHeader, SiteHeaderFallback } from "@/components/SiteHeader"
import { TooltipProvider } from "@/components/ui/tooltip"
import { currentSite } from "@/lib/data"
import { FEEDS } from "@/lib/feed"
import "./globals.css"

const geist = Geist({ subsets: ["latin"], variable: "--font-geist" })

export async function generateMetadata(): Promise<Metadata> {
  await connection()
  const site = await currentSite().catch(() => null)
  return {
    title: site?.title ?? "Status",
    description: site?.description || undefined,
    icons: [{ url: site?.faviconUrl ?? "/argus-icon.svg" }],
    // Feed readers find the incident feeds from any page.
    alternates:
      site && !site.private
        ? { types: Object.fromEntries(FEEDS.map((f) => [f.type, [{ url: f.path, title: `${site.title} incidents` }]])) }
        : undefined,
  }
}

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html lang="en" className={geist.variable}>
      <head>
        {/* After the built-in styles so user rules win at equal specificity.
            It's runtime config from the API, so it can't be imported. */}
        {/* eslint-disable-next-line @next/next/no-css-tags */}
        <link rel="stylesheet" href="/custom.css" precedence="high" />
      </head>
      <body className="argus min-h-screen">
        <TooltipProvider delayDuration={100}>
          <Suspense fallback={<SiteHeaderFallback />}>
            <SiteHeader />
          </Suspense>
          <main className="argus-main mx-auto max-w-page px-4 pb-12">{children}</main>
          <Suspense fallback={<SiteFooterFallback />}>
            <SiteFooter />
          </Suspense>
        </TooltipProvider>
      </body>
    </html>
  )
}
