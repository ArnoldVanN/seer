# Contributing to Seer

Thanks for helping out. Bug reports, docs fixes and code are all welcome.

## Before you start

For anything bigger than a small fix, open an issue first so we can agree on
the approach before you put time into it. Security issues go through
[SECURITY.md](SECURITY.md), not public issues.

## Development setup

Setup, dev ports and the repo layout are in the
[Development section of the README](README.md#development). In short:

```sh
pnpm install
pnpm gen
cp apps/web/.env.example apps/web/.env.local
pnpm dev
```

## Making changes

- **Protobuf or ent schema changes:** run `pnpm gen` and commit the generated
  code. CI fails if generated code is out of date.
- **Database schema changes:** after `pnpm gen`, add a migration with
  `scripts/migrate-diff.sh <name>` and commit it.
- **Config or behaviour changes:** update the docs in `apps/docs`, and
  `seer.example.yaml` and the Helm chart if they're affected.

## Checks

Run what CI runs before opening a PR:

| What                         | Command                                                |
| ---------------------------- | ------------------------------------------------------ |
| Go lint and unit tests       | `cd apps/server && pnpm lint && go test ./...`         |
| Integration tests (Postgres) | `scripts/test-integration.sh`                          |
| Lint web and docs            | `pnpm lint`                                            |
| Build everything             | `pnpm build`                                           |
| Protobuf lint                | `cd packages/protos && buf lint`                       |

## Pull requests

PRs are squash-merged, and the PR title becomes the commit message and the
changelog entry. It must follow
[Conventional Commits](https://www.conventionalcommits.org/):

```
feat(server): add SSH checker
fix(web): wrap long endpoint names on mobile
docs: explain maintenance windows
feat!: rename the alerts config key
```

The scope is optional. When you use one, it must be one of `server`, `web`,
`protos`, `chart`, `docs`, `ci`, `deps` or `release`. `feat` and `fix` show up
in the release notes, and `!` marks a breaking change.

Keep PRs focused on one change. Release PRs are handled by
[monotrack](https://github.com/ArnoldVanN/monotrack), so don't bump versions
or edit `CHANGELOG.md` yourself.

## License

By contributing, you agree that your contributions are licensed under the
[Apache License 2.0](LICENSE).
