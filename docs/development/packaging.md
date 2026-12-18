# Packaging Nostreka Tasks

`make build` creates `ntsk` with `CGO_ENABLED=0` and `kit_posthog_disabled`.
The build uses the checked-in web stub. Start from a clean checkout and skip
`web-embed`. No Node or Bun installation is required.

GitHub Actions runs the Go suite on Linux x64 and macOS arm64. The `tasks`
workflow artifact contains `ntsk-linux-x64.tar.gz`, `ntsk-darwin-arm64.tar.gz`,
`tasks-source.tar.gz` from the same commit, and `SHA256SUMS`. These are CI
artifacts. The workflow does not publish releases.

Keep `LICENSE` and `NOTICE` in every archive. The CLI embeds the same files
and prints them with `ntsk license`.
