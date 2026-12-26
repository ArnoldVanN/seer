## What

<!-- What does this change and why? Link the issue it closes, e.g. "Closes #12". -->

## How to test

<!-- Steps, config snippets or commands a reviewer can use to see it working. -->

## Checklist

- [ ] PR title follows [Conventional Commits](https://www.conventionalcommits.org/) (`feat(server): …`, `fix(web): …`)
- [ ] `pnpm gen` run and generated code committed, if protos or `ent/schema` changed
- [ ] Migration added with `scripts/migrate-diff.sh <name>`, if the schema changed
- [ ] Tests added or updated
- [ ] Docs (`apps/docs`), `argus.example.yaml` and the Helm chart updated, if config or behaviour changed
