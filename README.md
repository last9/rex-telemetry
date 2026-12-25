# rex-telemetry

Open-source **Rex Block** plugin (`io.last9.telemetry`) for inspecting telemetry files and live observability data natively inside [Superlogical Rex](https://www.superlogical.com/rex).

Built by [Last9](https://last9.io) under the Apache 2.0 license.

## What It Does

`rex-telemetry` ships two composable, non-terminal Rex block flavors from a single Go binary:

1. **`io.last9.telemetry.viewer` (Offline File Opener, Zero Account Required):**
   Registers as a native Rex opener for telemetry files on local or remote hosts:
   - `*.pprof` / `*.pb.gz` (CPU and heap profiles -> top functions and call tree)
   - `*.otlp.json` (OpenTelemetry trace dumps -> interactive span waterfall and attributes)
   - `*.jsonl` / `*.ndjson` (structured logs -> fast columnar filter and pattern grouping)
   - `*.parquet` (ClickHouse / OTel exports -> schema and virtualized scrolling)

2. **`io.last9.telemetry.explorer` (Live Workspace Explorer):**
   Connects to a live Last9 workspace (Managed SaaS or Glassbox BYOC inside your VPC) or a standard Prometheus/OTel endpoint:
   - Keyboard-first **Traces**, **Logs**, and **Metrics (PromQL)** views with zero PTY overhead
   - Floating trace inspection via Rex layers (`session.new_layer`)
   - Cross-host drag-and-drop export (`rex.data.bytes.v1`) to Finder or remote devboxes

3. **MCP-Like Agent Introspection:**
   Exposes typed block methods (`selection`, `context`, `trace_waterfall`, `set_filter`, `export_artifact`) to the Rex server so coding agents in adjacent panes can inspect what you highlighted without reading the screen or sending keystrokes.

## Project Layout

```text
rex-telemetry/
├── README.md                  # Overview and goals
├── LICENSE                    # Apache 2.0
├── go.mod                     # Zero-dependency core module (Go 1.27+)
├── docs/
│   ├── SPEC-v0.1.md           # Full v0.1 scope, flavors, openers, non-goals
│   ├── BLOCK-API.md           # Typed block RPC methods & event schemas
│   └── PROGRESS.md            # Resumable build checklist and next steps
├── pkg/
│   ├── model/                 # Core telemetry structs (Span, Trace, LogRow, ProfileNode, Selection)
│   ├── parsers/               # Zero-dep OTLP JSON + JSONL parsers (pprof & Parquet next)
│   └── rpc/                   # Structured Block API handler (selection, context, set_filter, etc.)
└── cmd/
    └── rex-block-telemetry/   # Entrypoint (CLI inspect harness now; Rex Block SDK adapter on release)
```

## Quick Test (Core Engine)

```bash
go test ./...
```

## Documentation & Resume

- Read [docs/SPEC-v0.1.md](docs/SPEC-v0.1.md) for the v0.1 architecture and design boundaries.
- Read [docs/BLOCK-API.md](docs/BLOCK-API.md) for the exact Rex block method and event contract.
- Read [docs/PROGRESS.md](docs/PROGRESS.md) to pick up where we left off.
