# Nostreka Tasks

`ntsk` is the task ledger in Nostreka AI: a Go daemon with a CLI, a terminal UI and an MCP server. This repository is an independent fork of [Kata](https://github.com/kenn-io/kata). See [contributing](docs/development/contributing.md) for the layout and [architecture](docs/design/architecture.md) for the design.

## Respect user agency

When designing or reviewing a feature, ask what concrete harm each restriction or repeated prompt prevents and whether a simpler safeguard would work as well. Consider the hundredth use as well as the first.

Give people safe defaults. Explain meaningful risks briefly, then honor their informed choice about their own data and how much to trust an agent. Keep that choice within the scope and duration they chose, make it easy to revoke, and protect other people’s rights.

## Rules

- **Ask before changing the persisted database schema or a production migration.** Name the backend and the exact change, and wait for consent to it; a feature request alone is not consent. Then follow [PostgreSQL migrations](docs/development/postgres-migrations.md).
- **Keep private names out of this public repository.** Use placeholders such as `example-workspace` or `daemon.example` in tests, docs, fixtures and pull requests.
- **Build headless.** Use `make build` without `web-embed`. The released binary contains a stub instead of the web UI. Ship LICENSE and NOTICE with `ntsk` and keep `ntsk license` working.
- **Update the docs with the behavior:** CLI flags, config keys, operator workflows and other user-facing contracts.

## Checks

CI builds `ntsk` and runs the Go suite on Linux and macOS. Run `make test` before you push, or `go test ./<package>` while working. After changing the HTTP API, run `make api-generate` and commit the result. CI does not test `web/`, so run `make web-check web-test` when you change it.

## Tickets

Work on this repository is tracked in the `kata` project: `ntsk list --project kata`. The project named in `.ntsk.toml` is not registered there. `ntsk quickstart` explains the workflow.

## Trust boundaries

Read the matching document before changing or reviewing security-sensitive code:

- Browser sessions, browser routes and event delivery to browsers: [web UI trust model](docs/design/web-ui-trust.md). The daemon code is live even though releases ship without the UI.
- Network access, tokens and proxies: [remote daemon](docs/operations/remote-daemon.md).
- `$PORT` deployments: [hosted mode](docs/operations/hosted-mode.md).
- Federation: [federation notes](docs/design/federation.md).

Two boundaries decide most security findings:

- **People with write access to this repository are trusted.** Don't add release or deployment steps to defend against them. Do flag untrusted pull-request code that receives secrets, credentials that cross origins, races that publish the wrong artifact, and private local files that enter a public build.
- **A hub that a spoke joined is trusted with that project.** A hostile hub is out of scope. Do fix a token sent to an origin it was not configured for (`--hub-token` is the only deliberate cross-origin path) and teardown or retry paths that strand state.
