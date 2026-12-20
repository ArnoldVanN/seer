import "server-only"
import { headers } from "next/headers"
import { currentSite, listPublicIncidents } from "./data"
import { statusLabel } from "./incidents"
import { headerOrigin } from "./origin"
import type { IncidentView } from "./types"

export const FEEDS = [
  { label: "Atom", path: "/incidents/feed.atom", type: "application/atom+xml" },
  { label: "RSS", path: "/incidents/feed.rss", type: "application/rss+xml" },
] as const

const escape = (s: string) =>
  s.replace(/[<>&"']/g, (c) => ({ "<": "&lt;", ">": "&gt;", "&": "&amp;", '"': "&quot;", "'": "&apos;" })[c]!)

const updated = (i: IncidentView) => i.updates[0]?.postedAt ?? i.startedAt

// The timeline as HTML, newest update first like the incident's page. The
// feed escapes it again, as its entry's content.
function timeline(i: IncidentView): string {
  return i.updates
    .map((u) => {
      const label = statusLabel(i.kind, u.status)
      const when = new Date(u.postedAt).toUTCString()
      const text = escape(u.message).replaceAll("\n", "<br>")
      return `<p><strong>${escape(label)}</strong> · ${escape(when)}<br>${text}</p>`
    })
    .join("\n")
}

// The first page of the site's incident history, the incidents with their
// whole timelines. Readers see an incident again when an update changes its
// updated time.
async function load() {
  const [site, { incidents }] = await Promise.all([currentSite(), listPublicIncidents("")])
  return { site, incidents, origin: headerOrigin(await headers()) }
}

function response(body: string, type: string) {
  return new Response(body, { headers: { "content-type": `${type}; charset=utf-8` } })
}

export async function atomFeed(): Promise<Response> {
  const { site, incidents, origin } = await load()
  const history = `${origin}/incidents`
  const entries = incidents.map(
    (i) => `  <entry>
    <id>${escape(`${history}/${i.id}`)}</id>
    <title>${escape(i.title)}</title>
    <link rel="alternate" type="text/html" href="${escape(`${history}/${i.id}`)}"/>
    <published>${i.startedAt}</published>
    <updated>${updated(i)}</updated>
    <content type="html">${escape(timeline(i))}</content>
  </entry>`,
  )
  const latest = incidents.map(updated).sort().at(-1) ?? new Date(0).toISOString()
  const xml = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <id>${escape(history)}</id>
  <title>${escape(`${site.title} incident history`)}</title>
  <link rel="alternate" type="text/html" href="${escape(history)}"/>
  <link rel="self" type="application/atom+xml" href="${escape(origin + FEEDS[0].path)}"/>
  <author><name>${escape(site.title)}</name></author>
  <updated>${latest}</updated>
${entries.join("\n")}
</feed>
`
  return response(xml, FEEDS[0].type)
}

export async function rssFeed(): Promise<Response> {
  const { site, incidents, origin } = await load()
  const history = `${origin}/incidents`
  const items = incidents.map(
    (i) => `    <item>
      <title>${escape(i.title)}</title>
      <link>${escape(`${history}/${i.id}`)}</link>
      <guid isPermaLink="true">${escape(`${history}/${i.id}`)}</guid>
      <pubDate>${new Date(i.startedAt).toUTCString()}</pubDate>
      <description>${escape(timeline(i))}</description>
    </item>`,
  )
  const xml = `<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">
  <channel>
    <title>${escape(`${site.title} incident history`)}</title>
    <link>${escape(history)}</link>
    <description>${escape(`Incidents and announcements of ${site.title}`)}</description>
    <atom:link rel="self" type="application/rss+xml" href="${escape(origin + FEEDS[1].path)}"/>
${items.join("\n")}
  </channel>
</rss>
`
  return response(xml, FEEDS[1].type)
}
