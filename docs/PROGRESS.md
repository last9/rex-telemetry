# Progress & Resume Log

**Last updated:** 2026-12-24
**Repo:** `github.com/last9/rex-telemetry` (Apache 2.0)
**Toolchain:** Go 1.24+ (zero external dependencies)

## Completed
- [x] Defined v0.1 scope in [SPEC-v0.1.md](SPEC-v0.1.md) and typed Block API in [BLOCK-API.md](BLOCK-API.md).
- [x] Extracted Rex `1.1.0-preview.4` (API rev 69) conventions in [REX-1.1-PREVIEW-SCHEMAS.md](REX-1.1-PREVIEW-SCHEMAS.md).
- [x] Implemented stdlib decoders for OTLP/JSON traces, JSONL logs (ANSI-sanitized), and raw/gzipped `.pprof` profiles (all sample types, formatted units, callers/callees call graph, live source snippet preview).
- [x] Implemented stdlib Last9 MCP Streamable HTTP client (`LAST9_ORG` + `LAST9_REFRESH_TOKEN` OAuth exchange, JSON + SSE, strict JSON-RPC ID validation) and `mcp status [--json]`.
- [x] Built file-browser-style **Last9 MCP Explorer** (`make explore`: Services / Exceptions -> Traces -> Nested Span Waterfall with `PageDown`/`PageUp`/`Ctrl+d`/`Ctrl+u` scrolling and live filter).
- [x] Built **two-way Human <-> Agent collaboration** over Darwin-safe per-pane Unix sockets (`selected` / `Option+Cmd+A` pane picker -> side agent; `focus --service/--trace/--span/--view` with deadlines -> explorer).
- [x] Verified under `go test -race -count=1 ./...` and `go vet ./...`, and shipped public repo + live demo.

## Next Steps
- [ ] Wire `internal/rexsdk` adapter as soon as Superlogical publishes the Rex Block SDK (replacing `pkg/ui` with a native non-terminal `rex.plugin` creator + `Enter` file openers + cross-host `drag`/`drop`).
- [ ] Add `[3] Alerts` tab (`get_alerts`), on-demand span attributes (`Enter` on a span), and correlated logs pivot (`L` -> `get_related_logs`) in the explorer.
- [ ] Add `.parquet` reader in `pkg/parsers/parquet.go`.
