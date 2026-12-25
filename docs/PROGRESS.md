# Progress & Resume Log

**Last updated:** 2026-12-24
**Repo target:** `github.com/last9/rex-telemetry` (Apache 2.0)
**Toolchain:** Go 1.27.3 (`darwin/arm64`)

## Completed
- [x] Studied Mitchell Hashimoto's Dec 21 non-terminal Rex Blocks demo (full 10-minute video) and Rex Server API docs (`block`, `block_creator`, `data.connect`, `server.plugin_restart`, `rex.plugin`).
- [x] Defined v0.1 scope in [SPEC-v0.1.md](SPEC-v0.1.md) (offline file opener + live Last9 explorer, zero PTY, zero bloat).
- [x] Defined structured agent-introspection contract in [BLOCK-API.md](BLOCK-API.md).
- [x] Initialized Go module and core packages (`pkg/model`, `pkg/parsers`, `pkg/rpc`, `cmd/rex-block-telemetry`).
- [x] Inspected local Rex installation and release channels:
  - Installed: `Rex.app 1.0.1 (build 2429)` on `stable-arm64` (`Rex 1.0.1`, API rev 31). Already supports `--block-dir` and `--block-plugin-reload`.
  - Preview (`preview-arm64`): `1.0.2 (build 2522)` today (currently bundles `Rex 1.0.1`; earlier `2490`/`2512` builds bundled the preview plugins).
  - Snapshot (`snapshot-arm64`): `1.0.3 (build 2524)` from Dec 24 21:56 UTC, bundling **`Rex 1.1.0-preview.4`** (63.1 MB, includes the non-terminal filesystem browser & generic viewer plugins).

## Next Steps (When Resuming)
- [ ] Switch Rex to **Snapshot** (`Settings > General > App Version > Update Channel > Snapshot`) to inspect `Rex 1.1.0-preview.4` block creators (`rex block types --json`) and opener conventions live.
- [ ] Implement real protobuf `.pprof` parser in `pkg/parsers/pprof.go` (using `google/pprof/profile` or stdlib `compress/gzip` + wire decoder).
- [ ] Implement real `.parquet` reader in `pkg/parsers/parquet.go`.
- [ ] Add `pkg/last9` live HTTP/PromQL/ClickHouse client (`LAST9_ENDPOINT`, `LAST9_API_KEY`).
- [ ] Wire `internal/rexsdk` adapter as soon as Superlogical publishes the Rex Block SDK.
