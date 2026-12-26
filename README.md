<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="apps/web/public/argus-logo-white.svg">
    <img src="apps/web/public/argus-logo.svg" alt="" width="96">
  </picture>
</p>

# Argus

Highly available, self-hosted status pages and uptime monitoring.

**📖 Documentation: [argus.arguscloud.app/docs](https://argus.arguscloud.app/docs)**
[![Docs status](https://status.arnovannieuwenhuyzen.com/badge/argus-arnovannieuwenhuyzen-com?label=docs)](https://status.arnovannieuwenhuyzen.com/e/argus-arnovannieuwenhuyzen-com)

Argus checks your endpoints (HTTP, TCP, DNS, ICMP, SSH, TLS, WebSocket, gRPC),
accepts heartbeats, and serves a public status page, plus private dashboards
for your team. It's configured from one YAML file, like
[Gatus](https://github.com/TwiN/gatus), but every replica is stateless, so you
can run as many as you want:

- **Bring your own Postgres.** All state is stored there, with no SQLite or local disk.
- **Checks are sharded across workers.** Kill one and its endpoints move to
  the others within ~15s. A check never runs twice for the same interval, and
  an alert never fires twice.
- **Alerts** to webhooks, Slack, Discord and email, queued in Postgres so a
  worker dying mid-send doesn't lose one.
- **Incidents and announcements** posted from the config editor or the admin
  API, with a timeline of status updates (Investigating, Identified,
  Monitoring, Resolved). Open ones are shown as banners on the site's status
  pages, and every site has its own incident history.
- **Subscribers** follow a site's incidents by email, with double opt-in and
  one-click unsubscribe, or with its Atom and RSS feeds.
- **Maintenance windows**, one-off or weekly, from the config file or the
  admin API. Checks keep running but don't count as downtime or alert.
- **Public and private dashboards** from one deployment. Private ones are
  served under `/internal`, behind OIDC or an admin login. Unlisted ones get no tab
  but keep their page and their endpoints' badges.
- **Several status pages, one deployment.** Each site has its own hostnames,
  branding and dashboards, while endpoints are shared and checked once.
- **Live updates** streamed to the browser, from any replica.
- **Long history without a time-series DB.** Rollups keep 2 years of hourly
  and unlimited daily history cheaply. Prometheus metrics are exported too.
- **Custom CSS** through a documented set of CSS variables and class names
  (the UI is Tailwind + shadcn/ui, themed from those variables).
- **Helm chart** with Gateway API routing.

## Quick start

```sh
cd deploy/compose
docker compose up -d --build
```

Open http://localhost:3000 for the public page and http://localhost:3000/internal
for the private one (user `admin`, password `admin`). The demo runs three Argus
replicas. `docker kill` one and the page keeps updating.

On Kubernetes:

```sh
helm install argus deploy/helm/argus \
  --set database.dsn='postgres://user:pass@db:5432/argus' \
  --set httpRoute.enabled=true \
  --set 'httpRoute.parentRefs[0].name=my-gateway' \
  --set 'httpRoute.hostnames[0]=status.example.com' \
  -f my-endpoints.yaml
```

## Configuration

```yaml
dashboards:
  - key: status
    title: Status
    visibility: public
    sections: [{ title: API, endpoints: [api] }]
  - key: ops
    title: Operations
    visibility: private
    allowedGroups: [sre]
    sections: [{ endpoints: [api] }]

endpoints:
  - key: api
    url: https://api.example.com/health
    interval: 30s
    conditions:
      - "[STATUS] == 200"
      - "[BODY].status == UP"
      - "[RESPONSE_TIME] < 500"
      - "[CERTIFICATE_EXPIRATION] > 7d"
```

The [documentation](https://argus.arguscloud.app/docs) covers the rest:

- [Configuration reference](https://argus.arguscloud.app/docs/configuration): every option
- [Theming](https://argus.arguscloud.app/docs/theming): custom CSS variables and class names
- [Push endpoints](https://argus.arguscloud.app/docs/push): monitor jobs and services that ping Argus instead of being checked
- [Architecture](https://argus.arguscloud.app/docs/architecture): how sharding and HA work

The docs site is built from `apps/docs`.

## Development

Needs Go 1.27+, Node 24+, pnpm, Docker, and `protoc-gen-go` /
`protoc-gen-connect-go` on your PATH.

```sh
pnpm install
pnpm gen                                     # protobuf (Go + TS) and ent code, after any schema change
cp apps/web/.env.example apps/web/.env.local # once
pnpm dev
```

`pnpm dev` starts Postgres (docker, :5433), applies migrations, seeds a year
of fake history for the `demo-api` endpoint, then runs the Go server
(`argus all` with `argus.example.yaml` and `apps/server/dev/email.yaml`), the Next.js dev server, the protos
watcher and the docs site together. Regenerate the demo history with
`cd apps/server && go run ./cmd/seed -force`, and skip seeding with
`scripts/dev-db-up.sh --no-seed`. Dev ports avoid the usual 3000/8080/9090:

|                      |                                                |
| -------------------- | ---------------------------------------------- |
| Status page          | http://localhost:3100                          |
| Private dashboards   | http://localhost:3100/internal (admin / admin) |
| Docs                 | http://localhost:3200                          |
| Public / private API | :18080 / :18081                                |
| Health, metrics      | http://localhost:19090/metrics                 |
| Emails (Mailpit)     | http://localhost:8025                          |

| Task                                      | Command                                      |
| ----------------------------------------- | -------------------------------------------- |
| Unit tests                                | `cd apps/server && go test ./...`            |
| All tests incl. Postgres (HA, visibility) | `scripts/test-integration.sh`                |
| New migration after editing `ent/schema`  | `pnpm gen && scripts/migrate-diff.sh <name>` |

Layout:

```
apps/server        Go: checks, scheduler, API (ConnectRPC), ent schema, migrations
apps/web           Next.js status pages
apps/docs          Documentation site (Fumadocs)
packages/protos    Protobuf API definitions, generated for Go and TypeScript
deploy/helm/argus   Helm chart
deploy/compose     docker compose HA demo
```

## Releases

`main` is production. Squash-merge feature branches with a
[Conventional Commits](https://www.conventionalcommits.org/) PR title (`feat:`,
`fix:`, `feat!:` …). [monotrack](https://github.com/ArnoldVanN/monotrack) then
keeps a release PR open with the next version and `CHANGELOG.md`. Merging it
tags `vX.Y.Z` and publishes the images, the Helm chart
(`oci://ghcr.io/arnoldvann/charts/argus`) and a GitHub release. See
`.github/workflows/release.yml`.

## To do

- [ ] Webhook subscribers: visitors of a status page subscribe a webhook URL to its incident updates, sent through netguard
- [ ] Worker regions: label replicas with a region, pin endpoints to regions or check them from each, and show results per region
- [ ] TimescaleDB mode
- [ ] MySQL support
- [ ] Sync config with a GitOps repo (open PRs from the editor, transfer endpoints between the editor and the repo)
- [ ] GitOps webhook: apply a push or merge to the repository at once, with the webhook's signature verified, instead of at the next one-minute poll
- [ ] Keep session groups current: refresh them with the provider's refresh token, and end sessions on OIDC back-channel logout
- [ ] Site-scoped editors: give a user editor rights on specific sites only, next to the global editor role. API calls check the site of what they change, and lists only show rows on those sites. Their editors then see their sites' audit log
- [ ] Audit log in the write's transaction: the admin API's entries are diffed from reads before and after the call, outside its transaction, so two writes to the same item at once can each list the other's changes. Take the reads and write the entry inside each handler's transaction
- [ ] Tests: OIDC against a real provider, Gateway API on kind, Playwright, scale

## License

[Apache License 2.0](LICENSE)
