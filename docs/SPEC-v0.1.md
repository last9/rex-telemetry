# v0.1 Specification: `rex-telemetry` (`io.last9.telemetry`)

**Status:** Draft (v0.1 Core Engine Scaffolding)
**License:** Apache 2.0
**Target Runtime:** Superlogical Rex Block SDK (external plugin declared via `rex.plugin` or `--block-dir`)

## 1. Design Thesis

Rex Blocks are not terminal emulators. They are remote, runtime-registered applications that:
- Render natively (Terminal UI grid first, graphical UI later) with no PTY, shell, or child process.
- Compose with other blocks via OS-style file/resource opener associations.
- Participate in native cross-host drag-and-drop over `rex.data.bytes.v1` streams.
- Expose structured methods and events to the Rex server so coding agents can inspect live UI state directly, the same way an MCP server exposes tools.

`rex-telemetry` applies those exact four primitives to observability data without trying to rebuild a browser APM dashboard inside Rex.

## 2. v0.1 Block Flavors

### Flavor A: `io.last9.telemetry.viewer` (Offline File & Artifact Opener)
- **Zero-account wedge:** Works on any local or remote machine running Rex Server with no SaaS signup.
- **Registered file associations (openers):**
  - `.pprof`, `.pb.gz` (protobuf profile format): flat/cum top functions, call tree, source `file:line` jump.
  - `.otlp.json` (OTLP/JSON `ExportTraceServiceRequest`): trace list, span waterfall, span attributes, events, status.
  - `.jsonl`, `.ndjson` (structured logs): virtualized 150k+ row table, field-level filter, emerging message pattern counts.
  - `.parquet` (Phase 2 of v0.1): schema inspection + fast columnar scroll over ClickHouse/OTel exports.
- **Security:** Strictly read-only, escape-sequence sanitized, bounded memory streaming for large files.

### Flavor B: `io.last9.telemetry.explorer` (Live MCP-Backed Telemetry Explorer)
- **Data backends:**
  - **Last9 MCP** (primary live backend for Managed SaaS and **Glassbox BYOC** inside the customer's AWS/GCP VPC): renders `get_service_summary`, `get_service_traces`, `get_trace_waterfall`, `get_emerging_log_patterns`, `get_top_functions`, `get_database_slow_queries`, and `prometheus_instant_query` natively inside Rex so humans do not have to read raw JSON inside an agent chat.
  - Standard Prometheus HTTP API (`PROMETHEUS_URL`) for open-protocol fallback.
- **Views:**
  - `1` Traces: slow/error traces for a service -> `Space` opens floating waterfall layer (`session.new_layer`), `Enter` opens peer `io.last9.telemetry.viewer` block.
  - `2` Logs: live structured log rows + ClickHouse emerging patterns.
  - `3` Profiles & Metrics: continuous profile hot functions, PromQL sparklines, and high-cardinality label breakdown.
- **Drag-and-drop (`data.connect`):**
  - Drag a selected trace out of the explorer (`kind: "data"`, `application/json`, no temp files) -> drops `.otlp.json` into Finder or onto a remote devbox filesystem block.
  - Drop a `.pprof` or `.otlp.json` file onto the block -> opens it immediately.
- **Protocol alignment:** Method and action shapes follow Rex `1.1.0-preview.4` (API rev 69) conventions documented in [REX-1.1-PREVIEW-SCHEMAS.md](REX-1.1-PREVIEW-SCHEMAS.md).

## 3. UI Paradigm Plan

- **v0.1 (Terminal UI grid paradigm):** Monospaced grid rendering via Rex Block SDK with mouse + vim-style keyboard navigation (`j/k`, `/`, `Enter`, `Space`, `1/2/3`, `y`).
- **v0.2 (Graphical UI paradigm):** Reuse the exact same `pkg/model` and `pkg/rpc` state engine to render native graphical flamegraphs, trace waterfalls, and latency heatmaps once Rex ships graphical block paradigms.

## 4. Explicit Non-Goals for v0.1

- No dashboard builder or saved-panel layout editor.
- No alert authoring UI or paging rotation management.
- No custom auth browser OAuth dance (use standard env vars / `rex.plugin` settings).
- No PTY or shell spawning inside the block.

## 5. Implementation Phases

1. **Phase 0 (Now, Pre-SDK):** Build and unit-test the SDK-agnostic Go core (`pkg/model`, `pkg/parsers`, `pkg/rpc`) plus a CLI harness (`cmd/rex-block-telemetry inspect <file>`) so parsers and structured RPC contracts are proven on real files.
2. **Phase 1 (Rex Preview Inspection):** Inspect Rex preview channel's shipping `fs` and `viewer` blocks via `rex block types --json` to align `options_schema`, opener registration, and method naming conventions.
3. **Phase 2 (Block SDK Release):** Implement `internal/rexsdk` adapter wrapping `pkg/model` + `pkg/rpc`, ship prebuilt binaries via GitHub Releases / Homebrew, and publish `github.com/last9/rex-telemetry`.
