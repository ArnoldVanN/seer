# Security policy

## Supported versions

Only the latest release gets security fixes. Seer is pre-1.0, so please upgrade
to the newest `v0.x.y` before reporting.

## Reporting a vulnerability

Please don't open a public issue. Report it privately through
[GitHub's private vulnerability reporting](https://github.com/ArnoldVanN/seer/security/advisories/new)
instead.

Include what you can of:

- the affected version and how Seer is deployed
- steps or a config to reproduce it
- what an attacker could do with it

You'll get a reply within a week. Once a fix is released, the advisory is
published and you're credited unless you'd rather not be.

## Scope

In scope: the Seer server, the web UI, the Helm chart and the published
container images. Issues in dependencies are welcome too if Seer's use of them
makes them exploitable.
