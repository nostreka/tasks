# Nostreka Tasks

Tasks is the task ledger in Nostreka AI. Its `ntsk` command, terminal UI and
MCP server share a local daemon. You can also use it on its own.

**Nostreka Tasks is an independent fork of [Kata](https://github.com/kenn-io/kata)
by Wes McKinney.** Neither Wes McKinney nor the Kata project is affiliated with
this fork. No endorsement is implied.

## Build and use

With [Go](https://go.dev/) as specified in [go.mod](go.mod) and Make installed,
run `make install` in this checkout. The default destination is `~/.local/bin`.
From a project directory, run

```sh
ntsk init
ntsk create "Review the import"
ntsk list
ntsk tui
```

`ntsk init` writes `.ntsk.toml`. Keep machine-specific connection settings in
`.ntsk.local.toml` or set `NTSK_SERVER` and `NTSK_AUTH_TOKEN`. The default SQLite
database is `~/.ntsk/tasks.db`. Use `NTSK_HOME` for another data directory or
`NTSK_DSN` to select a database explicitly.

Run `ntsk quickstart` for the agent workflow or `ntsk mcp serve` for the
[`tasks` MCP server](docs/reference/mcp.md). See the [CLI reference](docs/reference/cli.md),
[configuration](docs/reference/configuration.md) and [backup and restore guide](docs/operations/backup-restore.md).

## Development

`make build` builds `./ntsk` without the browser UI or telemetry. `make test`
runs the Go suite. GitHub Actions tests Linux and macOS and packages the CLI
and source for each successful run. See [packaging](docs/development/packaging.md).

## License

[MIT](LICENSE), copyright (c) 2026 Wes McKinney. Keep [NOTICE](NOTICE) and
[LICENSE](LICENSE) with redistributions. `ntsk license` prints both from the binary.
