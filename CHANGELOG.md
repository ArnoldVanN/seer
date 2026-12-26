# Changelog

## [v0.4.0](https://github.com/ArnoldVanN/argus/compare/v0.3.6...v0.4.0) - 2026-12-26

### ⚠ Breaking Changes

- rename Seer to Argus ([c8ae2cb](https://github.com/ArnoldVanN/argus/commit/c8ae2cb2135d14868f84b8514b982414bc642c97))
  > every Seer name changed and none of the old names are kept as aliases. Configs, environment variables, custom CSS, dashboards built on the metrics and RPC clients must switch to the Argus names.

## [v0.3.6](https://github.com/ArnoldVanN/seer/compare/v0.3.5...v0.3.6) - 2026-12-22

### Features

- add an audit log ([#86](https://github.com/ArnoldVanN/seer/pull/86)) ([b2ac4e6](https://github.com/ArnoldVanN/seer/commit/b2ac4e6bcb95a3908365a6bb591efea708692ac7))

### Other

- update seer docs domain name ([#84](https://github.com/ArnoldVanN/seer/pull/84)) ([f61a83f](https://github.com/ArnoldVanN/seer/commit/f61a83f99863b94e19136430d66852ad4fc938d3))

## [v0.3.5](https://github.com/ArnoldVanN/seer/compare/v0.3.4...v0.3.5) - 2026-12-21

### Bug Fixes

- link the first dashboard tab to the view's root ([#82](https://github.com/ArnoldVanN/seer/pull/82)) ([1cf6b99](https://github.com/ArnoldVanN/seer/commit/1cf6b994696a86864726a23d2832137a2c85d7b7))

## [v0.3.4](https://github.com/ArnoldVanN/seer/compare/v0.3.3...v0.3.4) - 2026-12-21

### Features

- limit a site's confirmed email subscribers ([#79](https://github.com/ArnoldVanN/seer/pull/79)) ([ff0515a](https://github.com/ArnoldVanN/seer/commit/ff0515abb7993c836c38dc8d3107cb5654937e5a))

## [v0.3.3](https://github.com/ArnoldVanN/seer/compare/v0.3.2...v0.3.3) - 2026-12-21

### Features

- public-only sites for pages hosted for others ([#77](https://github.com/ArnoldVanN/seer/pull/77)) ([c41afee](https://github.com/ArnoldVanN/seer/commit/c41afee632f7bfeea8876c7e838fef5fe8932931))
- configurable session length and nested OIDC groups claims ([#75](https://github.com/ArnoldVanN/seer/pull/75)) ([996d1b6](https://github.com/ArnoldVanN/seer/commit/996d1b68bedc66b3b2a480cabbad1471df3827af))

## [v0.3.2](https://github.com/ArnoldVanN/seer/compare/v0.3.1...v0.3.2) - 2026-12-21

### Bug Fixes

- **docker:** install corepack, which node 26 no longer bundles ([3d88693](https://github.com/ArnoldVanN/seer/commit/3d8869333e8015c184dcb8d19a50d051cdcfd380))

## [v0.3.1](https://github.com/ArnoldVanN/seer/compare/v0.3.0...v0.3.1) - 2026-12-21

### Features

- admin status service for private dashboards ([#71](https://github.com/ArnoldVanN/seer/pull/71)) ([fd03c4f](https://github.com/ArnoldVanN/seer/commit/fd03c4fb61a069e54ff35fafe79162f6c34e3e0c))
- guard the powered by footer css ([#70](https://github.com/ArnoldVanN/seer/pull/70)) ([1d317bc](https://github.com/ArnoldVanN/seer/commit/1d317bc4bb01e644a3b2f7e55ed115aad5d5a271))
- rotate SEER_SECRETS_KEY automatically ([#67](https://github.com/ArnoldVanN/seer/pull/67)) ([3e25e15](https://github.com/ArnoldVanN/seer/commit/3e25e1584cdc1ad3c98a037eb6be32474047f8a5))
- email subscribers and incident feeds ([#63](https://github.com/ArnoldVanN/seer/pull/63)) ([d1ae9d2](https://github.com/ArnoldVanN/seer/commit/d1ae9d20e0498a5319e8fb45a7474126c4f33c90))

### Bug Fixes

- **deps:** update all non-major dependencies ([#64](https://github.com/ArnoldVanN/seer/pull/64)) ([f84e752](https://github.com/ArnoldVanN/seer/commit/f84e75210f67341c7b79624bf63b4e7a79eab98c))

### Other

- **deps:** update dependency node to v26 ([#69](https://github.com/ArnoldVanN/seer/pull/69)) ([d5e5300](https://github.com/ArnoldVanN/seer/commit/d5e530047c5805b675eb1771af2f8a184151d46f))
- **deps:** update dependency eslint to v10 ([#68](https://github.com/ArnoldVanN/seer/pull/68)) ([19ceec8](https://github.com/ArnoldVanN/seer/commit/19ceec88eb60cc2a7283bf74a76ee6e5b09971c8))
- **deps:** update azure/setup-helm action to v5 ([#65](https://github.com/ArnoldVanN/seer/pull/65)) ([2bdc7bf](https://github.com/ArnoldVanN/seer/commit/2bdc7bff232b054c58798b138ea687db0efb9107))

## [v0.3.0](https://github.com/ArnoldVanN/seer/compare/v0.2.0...v0.3.0) - 2026-12-20

### ⚠ Breaking Changes

- site-scoped keys ([#61](https://github.com/ArnoldVanN/seer/pull/61)) ([038abb4](https://github.com/ArnoldVanN/seer/commit/038abb4aa114756a6c3bc7d0d42b35eab9e460d1))
  > a site's push endpoint is pinged at /push/<site>/<key>. Admin API gets and deletes of dashboards, endpoints, alert targets and maintenance windows take the item's site with its key.
- alert targets replace alerting providers ([#56](https://github.com/ArnoldVanN/seer/pull/56)) ([808f87a](https://github.com/ArnoldVanN/seer/commit/808f87a570422b52f028ac58218071b7aecf50e9))
  > alerting is replaced by alertTargets and smtp, and an alert's type is replaced by target. The admin proto renumbers the Alert and AlertTarget fields. Webhook payloads no longer include alertType.

### Features

- incidents and announcements ([#62](https://github.com/ArnoldVanN/seer/pull/62)) ([a748825](https://github.com/ArnoldVanN/seer/commit/a748825c27c2a0196799af3a2ce04c0b1ac46bd3))
- site repositories for GitOps ([#60](https://github.com/ArnoldVanN/seer/pull/60)) ([479f610](https://github.com/ArnoldVanN/seer/commit/479f6103f5dd06ca795afe6060fbbe63b341a6ae))
- restricted network mode against SSRF ([#59](https://github.com/ArnoldVanN/seer/pull/59)) ([24f6070](https://github.com/ArnoldVanN/seer/commit/24f6070263ba6eb3f2bd2f4273d7f80fce24708b))
- GitOps sync and encrypted secrets for the config editor ([#58](https://github.com/ArnoldVanN/seer/pull/58)) ([04decc1](https://github.com/ArnoldVanN/seer/commit/04decc120a70d9e9f609cc043d92a3ec454c59d1))

## [v0.2.0](https://github.com/ArnoldVanN/seer/compare/v0.1.10...v0.2.0) - 2026-12-18

### ⚠ Breaking Changes

- config editor for sites, dashboard sections replace endpoint groups ([#52](https://github.com/ArnoldVanN/seer/pull/52)) ([58ff602](https://github.com/ArnoldVanN/seer/commit/58ff602dae33bbd3c87ce33280b86b93b7832c22))
  > group on endpoints, groups and endpoints on dashboards, and groups on maintenance windows are no longer accepted. Proto field numbers changed, so the web app and server must be deployed together.

### Features

- config editor for maintenance windows and alert targets ([#55](https://github.com/ArnoldVanN/seer/pull/55)) ([c588689](https://github.com/ArnoldVanN/seer/commit/c5886893470f54281c059d6f66eaca4c8455aeef))
- check templates for new endpoints ([#54](https://github.com/ArnoldVanN/seer/pull/54)) ([ab68a43](https://github.com/ArnoldVanN/seer/commit/ab68a43d8281a6caa82004a74d0f4020fed08937))
- **web:** create items from the config editor's pickers ([#53](https://github.com/ArnoldVanN/seer/pull/53)) ([3fa9af2](https://github.com/ArnoldVanN/seer/commit/3fa9af2d27b39491111f13b93491f9b608429657))
- **web:** navbar with config and account menus, public/private view switch ([#49](https://github.com/ArnoldVanN/seer/pull/49)) ([713ed9d](https://github.com/ArnoldVanN/seer/commit/713ed9d2df535959ab5ebd6050feb7783060b5d7))

### Bug Fixes

- **server:** list editor-made dashboards on their sites ([#51](https://github.com/ArnoldVanN/seer/pull/51)) ([ae369fd](https://github.com/ArnoldVanN/seer/commit/ae369fd3b35003c975db8bb41a97c2bfe3bdc6d9))

## [v0.1.10](https://github.com/ArnoldVanN/seer/compare/v0.1.9...v0.1.10) - 2026-12-16

### Features

- config editor for dashboards ([#48](https://github.com/ArnoldVanN/seer/pull/48)) ([c3d66de](https://github.com/ArnoldVanN/seer/commit/c3d66de4079c7c0e3201f4d4ea76ffd525126e4f))
- user management with roles ([#45](https://github.com/ArnoldVanN/seer/pull/45)) ([d1239a2](https://github.com/ArnoldVanN/seer/commit/d1239a2e0ef2631b5f6c750251b3a104cf2c2dc5))
- config editor for endpoints ([#44](https://github.com/ArnoldVanN/seer/pull/44)) ([79a1cec](https://github.com/ArnoldVanN/seer/commit/79a1cecb2149b79b67a48ecc39152248e7df719b))
- load config from several files or a directory ([#41](https://github.com/ArnoldVanN/seer/pull/41)) ([481e5e9](https://github.com/ArnoldVanN/seer/commit/481e5e9ba5ccef3936f72ccc0a9c5ccbf9f81dcb))

### Bug Fixes

- **deps:** update all non-major dependencies ([#46](https://github.com/ArnoldVanN/seer/pull/46)) ([c4f0a60](https://github.com/ArnoldVanN/seer/commit/c4f0a60a07b8379b1eeb190aaa617bad990859f2))

### Other

- run golangci-lint instead of go vet ([#43](https://github.com/ArnoldVanN/seer/pull/43)) ([1737781](https://github.com/ArnoldVanN/seer/commit/173778120f81994a60c7d86671233a7c61093235))

## [v0.1.9](https://github.com/ArnoldVanN/seer/compare/v0.1.8...v0.1.9) - 2026-12-11

### Features

- JSON badges ([#38](https://github.com/ArnoldVanN/seer/pull/38)) ([22344dc](https://github.com/ArnoldVanN/seer/commit/22344dcf980720729dbaa540a105ddefd11799ed))

### Other

- **deps:** update module golang.org/x/net to v0.64.0 [security] ([#40](https://github.com/ArnoldVanN/seer/pull/40)) ([8d5f534](https://github.com/ArnoldVanN/seer/commit/8d5f534b33dc16754a524c5720fd03bc88e8458c))

## [v0.1.8](https://github.com/ArnoldVanN/seer/compare/v0.1.7...v0.1.8) - 2026-12-09

### Features

- ssh, tls, starttls, websocket and grpc checks, and client options ([#35](https://github.com/ArnoldVanN/seer/pull/35)) ([6b1fe20](https://github.com/ArnoldVanN/seer/commit/6b1fe205c452bd9ef924c8afa49ec402a8d4c156))

## [v0.1.7](https://github.com/ArnoldVanN/seer/compare/v0.1.6...v0.1.7) - 2026-12-08

### Features

- maintenance windows ([#34](https://github.com/ArnoldVanN/seer/pull/34)) ([8cad3e3](https://github.com/ArnoldVanN/seer/commit/8cad3e3b5e3bab9b82653d7148e8c33689309aca))

### Bug Fixes

- mobile history bars ([#32](https://github.com/ArnoldVanN/seer/pull/32)) ([a946741](https://github.com/ArnoldVanN/seer/commit/a9467414df3f42f9700548098f7ef6a6f43c459d))
- **deps:** update all non-major dependencies ([#25](https://github.com/ArnoldVanN/seer/pull/25)) ([d85b23d](https://github.com/ArnoldVanN/seer/commit/d85b23d6477089e601f2d2838d2abc0e488d99a2))

### Other

- **deps:** update module github.com/gohugoio/hugo to v0.170.0 [security] ([#28](https://github.com/ArnoldVanN/seer/pull/28)) ([826ad00](https://github.com/ArnoldVanN/seer/commit/826ad00e8bd3738a4a885f20f7d94a406fcbd4b8))
- **deps:** lock file maintenance ([#27](https://github.com/ArnoldVanN/seer/pull/27)) ([6f6cbcd](https://github.com/ArnoldVanN/seer/commit/6f6cbcd725ba64f6a08b7ebc5dfe6675f33dfb03))

## [v0.1.6](https://github.com/ArnoldVanN/seer/compare/v0.1.5...v0.1.6) - 2026-11-25

### Features

- **server:** add paused endpoints ([#24](https://github.com/ArnoldVanN/seer/pull/24)) ([db599c8](https://github.com/ArnoldVanN/seer/commit/db599c838188e1878c97a89541ec1839f7d796b5))
- **server:** add unlisted dashboards ([#22](https://github.com/ArnoldVanN/seer/pull/22)) ([3998e77](https://github.com/ArnoldVanN/seer/commit/3998e777116d0586cd135c62f164c9a16792ae8c))

## [seer v0.1.5] - 2026-11-23

### Bug Fixes

- **deps:** update all non-major dependencies (#16) (f386c37)

## [seer v0.1.4] - 2026-11-20

### Bug Fixes

- **deps:** update dependency next to v16.4.5 [security] (#17) (e14d3c0)

### Other

- **deps:** update pnpm to v10.34.5 [security] (#13) (c6808d1)
- **deps:** update module golang.org/x/net to v0.62.0 [security] (#12) (acafd9e)
- **deps:** update module github.com/andybalholm/brotli to v1.2.7 [security] (#11) (b251888)

## [seer v0.1.3] - 2026-11-10

### Bug Fixes

- **deps:** patch vulnerable dev dependencies (a1aa801)

### Other

- **protos:** commit generated protobuf and ent code (4e353da)

## [seer v0.1.2] - 2026-11-09

### Features

- custom domain check (9398687)
- per-site alert targets through the admin API (56f6a77)
- admin API and DB-backed sites, dashboards and endpoints (e4d8814)
- add apache 2.0 license (03b3a4a)

### Other

- rename module path (3a98375)

## [seer v0.1.1] - 2026-11-03

### Features

- push endpoint (0d498b7)

## [seer v0.1.0] - 2026-11-03

### ⚠ Breaking Changes

- harden login redirects, public check errors, secrets and SMTP TLS (5a5ba88)

### Features

- keep sessions in Postgres (ff569a1)
- **web:** add status and uptime SVG badges for public endpoints (b7003fa)

## [seer v0.0.6] - 2026-10-29

### Features

- **server:** show failed conditions, URL and downtime in alerts (2fdac7a)

## [seer v0.0.5] - 2026-10-29

### Features

- **server:** send alerts to webhook, Slack, Discord and email from a Postgres queue (0b51007)
- dashboard/endpoint descriptions, default ranges, footer options and consistent history bars (52a60d8)

### Bug Fixes

- **web:** add SEER_FORCE_HTTPS for proxies that don't forward the https scheme (512fed2)

## [seer v0.0.4] - 2026-10-29

### Bug Fixes

- **web:** run as numeric uid (bece6af)

## [seer v0.0.3] - 2026-10-29

### Bug Fixes

- **chart:** sanitize build metadata in helm.sh/chart label (b642ee2)

## [seer v0.0.2] - 2026-10-29

### Bug Fixes

- **chart:** duplicate instance label on deployments (e800202)
- **server:** slow build (2d0b13b)

### Other

- **docs:** update development page (490a4a0)

## [seer v0.0.1] - 2026-10-29

### Other

- Initial release

