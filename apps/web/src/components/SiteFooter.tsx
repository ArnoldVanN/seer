import { connection } from "next/server"
import { currentSite } from "@/lib/data"

const footerClass = "argus-footer mx-auto max-w-page space-y-2 px-4 pb-8 text-center text-xs text-muted-foreground"
const linkClass = "underline underline-offset-2 hover:text-foreground"

export async function SiteFooter() {
  await connection()
  const site = await currentSite().catch(() => null)
  return (
    <footer className={footerClass}>
      {site?.footer && <p className="argus-footer-text whitespace-pre-line">{site.footer}</p>}
      {site?.footerLinks.length ? (
        <nav className="argus-footer-links flex flex-wrap justify-center gap-x-4 gap-y-1" aria-label="Footer">
          {site.footerLinks.map((l) => (
            <a key={l.url} href={l.url} className={linkClass}>
              {l.name}
            </a>
          ))}
        </nav>
      ) : null}
      {!site?.hidePoweredBy && <PoweredBy />}
    </footer>
  )
}

export function SiteFooterFallback() {
  return (
    <footer className={footerClass}>
      <PoweredBy />
    </footer>
  )
}

// Keeps the credit visible against custom CSS, so hidePoweredBy is the only
// setting that removes it. As a separate stylesheet, it can't be absorbed by
// an unclosed comment or block in the custom CSS. It isn't hoisted into
// <head>, so it comes after the site's and the dashboard's CSS.
const poweredByGuard =
  ":root body .argus-footer.argus-footer.argus-footer, :root body .argus-footer .argus-powered-by.argus-powered-by.argus-powered-by" +
  "{display:block!important;visibility:visible!important;opacity:1!important;position:static!important;" +
  "transform:none!important;clip-path:none!important;height:auto!important;max-height:none!important;overflow:visible!important;" +
  "font-size:0.75rem!important;color:var(--argus-muted)!important}"

function PoweredBy() {
  return (
    <>
      <style>{poweredByGuard}</style>
      <p className="argus-powered-by">
        Powered by{" "}
        <a href="https://github.com/ArnoldVanN/argus" className={linkClass}>
          Argus
        </a>
      </p>
    </>
  )
}
