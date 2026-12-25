# Progress & Resume Log

**Last updated:** 2026-12-24
**Repo target:** `github.com/last9/rex-telemetry` (Apache 2.0)
**Toolchain:** Go 1.27.3 (`darwin/arm64`)

## Completed
- [x] Studied Mitchell Hashimoto's Dec 21 non-terminal Rex Blocks demo (full 10-minute video) and Rex Server API docs (`block`, `block_creator`, `data.connect`, `server.plugin_restart`, `rex.plugin`).
- [x] Defined v0.1 scope in [SPEC-v0.1.md](SPEC-v0.1.md) (offline file opener + live Last9 explorer, zero PTY, zero bloat).
- [x] Defined structured agent-introspection contract in [BLOCK-API.md](BLOCK-API.md).
- [x] Initialized Go module and core packages (`pkg/model`, `pkg/parsers`, `pkg/rpc`, `cmd/rex-block-telemetry`).
- [x] Inspected live `rex 1.1.0-preview.4` (API rev 69) creators (`com.superlogical.fs.browser`, `com.superlogical.viewer.file`, `com.superlogical.audio`) and saved conventions in [REX-1.1-PREVIEW-SCHEMAS.md](REX-1.1-PREVIEW-SCHEMAS.md).
- [x] Implemented stdlib `.pprof` protobuf/gzip parser (`pkg/parsers/pprof.go`) with unit tests.
- [x] Implemented live Last9 / Prometheus PromQL client (`pkg/last9/client.go`) with `httptest` unit tests.
- [x] Implemented interactive `view` mode (`pkg/ui/viewer.go`) + live Unix socket RPC (`pkg/rpc/socket.go`: `selected`, `context`, `trace_waterfall`) so agents in adjacent Rex panes can query highlighted telemetry.
- [x] Implemented Rex `1.1.0-preview.4` Lua bridge (`rex/telemetry.lua`) reading `com.superlogical.fs.selected` -> opening `rex-block-telemetry view` in a split or floating layer (`session.new_layer`).

## Next Steps (When Resuming)
- [ ] Reach out to Mitchell / Superlogical for early Block SDK access to replace `pkg/ui` + Unix socket with a native `rex.plugin` adapter (`internal/rexsdk`).
- [ ] Add `.parquet` reader in `pkg/parsers/parquet.go`.
- [ ] Add live Last9 traces/logs endpoints to `pkg/last9` alongside PromQL.
