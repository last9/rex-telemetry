# rex-telemetry

Open-source **Rex Block** plugin (`io.last9.telemetry`) for inspecting telemetry files and live observability data natively inside [Superlogical Rex](https://www.superlogical.com/rex).

Built by [Last9](https://last9.io) under the Apache 2.0 license.

> **Thesis:** MCP gave coding agents structured access to production telemetry. Rex Blocks give humans a localhost-speed native UI over that exact same MCP data, while letting humans and agents share the exact same live selection.

## What It Does

`rex-telemetry` ships two composable, non-terminal Rex block flavors from a single zero-dependency Go binary:

1. **`io.last9.telemetry.viewer` (Offline File Opener, Zero Account Required):**
   Registers as a native Rex opener for telemetry files on local or remote hosts:
   - `*.pprof` / `*.pb.gz` (CPU and heap profiles -> flat%/cum% top functions and `file:line`)
   - `*.otlp.json` (OpenTelemetry trace dumps -> interactive span waterfall and attributes)
   - `*.jsonl` / `*.ndjson` (structured logs -> fast columnar filter with ANSI sanitization)
   - `*.parquet` (ClickHouse / OTel exports, planned for v0.1)

2. **`io.last9.telemetry.explorer` (Live MCP-Backed Explorer):**
   Connects to **Last9 MCP** (Managed SaaS or Glassbox BYOC inside your VPC) or a standard Prometheus HTTP API:
   - Keyboard-first **Traces**, **Logs**, **Profiles**, and **Metrics (PromQL)** views with zero PTY overhead
   - Floating trace inspection via Rex layers (`session.new_layer`)
   - Cross-host drag-and-drop (`kind: "data"`, `rex.data.bytes.v1`) to Finder or remote devboxes without temp files

3. **Shared Human + Agent Introspection:**
   Exposes typed block methods aligned with Rex `1.1.0-preview.4` (API rev 69) conventions (`selected`, `context`, `trace_waterfall`, `filter`, `clear_filter`, `show_view`, `toggle_inspector`, `drag`, `drop`) so coding agents in adjacent panes can inspect whatever span, log, or profile frame you highlighted without reading the screen.

## Quickstart (Pre-SDK Core + Rex `1.1.0-preview.4` Bridge)

While Superlogical's public Block SDK is pending, the Go core, interactive viewer, and Last9 MCP client work today:

```bash
make test                                  # run OTLP, JSONL, pprof, MCP, and PromQL tests
make run                                   # inspect testdata/sample.otlp.json as JSON
make view                                  # open interactive trace waterfall + live RPC socket
```

### Trying the `.pprof` Viewer

Open the included Go memory profile (or any local/remote `.pprof` / `.pb.gz` file):

```bash
make view FILE=testdata/sample.pprof
# or generate a fresh profile from any Go package:
go test -memprofile=/tmp/mem.pprof ./pkg/rpc && ./rex-block-telemetry view /tmp/mem.pprof
```

Interactive controls inside the `.pprof` viewer:
- `j` / `k` (or arrow keys): move selection
- `Ctrl+d` / `Ctrl+u`, `g` / `G`: half-page scroll, jump to top/bottom
- `v` or `Tab`: cycle sample type (`inuse_space`, `alloc_space`, `inuse_objects`, `alloc_objects`, `cpu`)
- `s`: cycle sort order (`cum` -> `flat` -> `name`)
- `/` then type + `Enter`: live filter by function or file (`c` to clear)
- `i`: toggle the inspector (shows `← caller`, `→ callee`, and a live source snippet around `file:line`)
- `q`: quit

While `make view` is running, query the live highlighted span, log row, or pprof frame (including callers, callees, and `file:line`) from another Rex pane or coding agent:

```bash
./rex-block-telemetry selected
./rex-block-telemetry context
```

### Live Last9 MCP Mode

`rex-telemetry` speaks MCP JSON-RPC 2.0 over Streamable HTTP (JSON and SSE) so you can inspect live Last9 production traces and continuous profiles in the same interactive viewer. It exchanges `LAST9_REFRESH_TOKEN` at `https://app.last9.io/api/v4/oauth/access_token` automatically:

```bash
make build
export LAST9_ORG="<your-org-slug>"
export LAST9_REFRESH_TOKEN="<your-last9-refresh-token>"
# Optional: set LAST9_MCP_URL explicitly to override https://app.last9.io/api/v4/organizations/<org>/mcp

# 1. Verify connectivity and list active environments / firing alerts
./rex-block-telemetry mcp overview

# 2. Open an interactive waterfall for a live trace (j/k, i inspector, q quit)
./rex-block-telemetry mcp trace <32-char-trace-id>

# 3. Open an interactive continuous profile for a service (cpu | alloc | wall)
./rex-block-telemetry mcp profile <service-name> cpu
```

While a live MCP trace or profile is open, any coding agent in an adjacent Rex pane can query whatever span or function you currently have highlighted:

```bash
./rex-block-telemetry selected
./rex-block-telemetry context
```

### Rex `1.1.0-preview.4` Command Palette Integration

Load `rex/telemetry.lua` from `~/.config/rex/init.lua` and run `rex config reload`:

```lua
local tel = dofile("/path/to/rex-telemetry/rex/telemetry.lua")
tel.setup({ repo_dir = "/path/to/rex-telemetry", bin = "/path/to/rex-telemetry/rex-block-telemetry" })
```

This binds **`Option+Cmd+T`** (open the file selected in `com.superlogical.fs.browser`) and registers five Command Palette actions:
- `Telemetry: View Selected File in Split`
- `Telemetry: View Selected File in Floating Layer`
- `Telemetry: Open Live Last9 Trace (MCP)…`
- `Telemetry: Open Live Last9 Profile (MCP)…`
- `Telemetry: Run Live PromQL Query…`

## Project Layout

```text
rex-telemetry/
├── Makefile                    # build, test, run, view, clean
├── LICENSE                     # Apache 2.0
├── go.mod                      # Zero-dependency Go module
├── docs/
│   ├── SPEC-v0.1.md            # v0.1 scope, flavors, MCP backend, non-goals
│   ├── BLOCK-API.md            # Typed block RPC methods & event schemas
│   ├── REX-1.1-PREVIEW-SCHEMAS.md # Extracted Rex 1.1.0-preview.4 (rev 69) conventions
│   └── PROGRESS.md             # Build status and milestones
├── pkg/
│   ├── model/                  # Span, Trace, LogRow, ProfileNode, Selection, Context
│   ├── parsers/                # Stdlib OTLP JSON, JSONL, and protobuf/gzip pprof decoders
│   ├── mcp/                    # Stdlib MCP Streamable HTTP client + Last9 MCP mappers
│   ├── last9/                  # Live Prometheus / Last9 PromQL HTTP client
│   ├── rpc/                    # BlockState methods + local Unix socket RPC
│   └── ui/                     # Thin interactive viewer (swapped for Block SDK on release)
├── rex/
│   └── telemetry.lua           # Rex 1.1.0-preview.4 bridge for fs.browser and MCP actions
├── testdata/
│   └── sample.otlp.json        # Sample OTLP trace fixture
└── cmd/
    └── rex-block-telemetry/    # Binary entrypoint (inspect, view, selected, context, promql)
```
