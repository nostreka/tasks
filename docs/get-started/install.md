# Install Nostreka Tasks

Install Make and the Go version specified in [go.mod](../../go.mod), then run

```sh
git clone https://github.com/nostreka/tasks.git
cd tasks
make install
~/.local/bin/ntsk version
```

Add `~/.local/bin` to your `PATH` or choose another directory with `GOBIN`.
To build without installing, run `make build` and use `./ntsk`.

The build includes the terminal UI and MCP server. The browser UI is excluded.
See [Quickstart](quickstart.md) for your first project.
