# vscroxy

A native Go desktop app for capturing and replaying HTTP(S), drawn with
[MyGo](https://github.com/egoist/mygo); no web view. `go test ./...` and CI
enforce package boundaries (`internal/arch`), the persisted-format procedure
(`internal/store/formats_test.go`), modern idioms (`go fix -diff`), gofmt,
staticcheck and the message catalogs. This file holds only what they cannot.

- Engine packages (`request`, `imports`, `httpfile`, `upstream`, `capture`,
  `store`, ...) stay usable without a window; screens live in `internal/app`
  and use `internal/uikit`'s roles and components, never raw colors or sizes.
- Persisted formats are all version 1 until 0.1.0 is released; until then
  change a format in place. After the release, changing what a persisted file
  means gives that format its own `Current: N+1` in
  `internal/store/formats.go` with one pure `Step`; the store tests then say
  which fixtures to add. In-memory APIs change directly, without deprecation
  shims.
- User feedback goes through `notify` (`internal/app/notify.go`). Never log
  request contents or credentials.
- `third_party/go-mitmproxy/` is a locally patched dependency; see its
  `VSCROXY.md` before changing it.

## Build and test

Go is at `/usr/local/go`; `.agents/setup` installs it and the GTK libraries.

```bash
go build ./... && go vet ./... && go test ./...
go run ./cmd/vscroxy   # reads settings from ~/.vscroxy
```

## MyGo

Its source, `docs/ui/` and `AGENTS.md` ship in the module cache at
`go list -m -f '{{.Dir}}' github.com/egoist/mygo`. Read `docs/ui/` before
reaching for a widget. `~/.cache/mygo` is its runtime cache and must stay
writable.
