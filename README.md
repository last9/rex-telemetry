# rex-telemetry

Open-source **Rex Block** plugin (`io.last9.telemetry`) for inspecting telemetry files and live observability data natively inside [Superlogical Rex](https://www.superlogical.com/rex).

Built by [Last9](https://last9.io) under the Apache 2.0 license.

> **Thesis:** MCP gave coding agents structured access to production telemetry. Rex Blocks give humans a localhost-speed native UI over that exact same MCP data, while letting humans and agents share the exact same live selection.

[![Watch the 90-second demo on X](docs/demo-preview.png)](https://x.com/nishantmodak/status/2136316501527531524)

*[Watch the 90-second live demo on X →](https://x.com/nishantmodak/status/2136316501527531524)*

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

Install directly with Go 1.24+ or build from source:

```bash
go install github.com/last9/rex-telemetry/cmd/rex-block-telemetry@latest
```

Or clone and run locally (copy `.env.example` to `.env` for live Last9 MCP):

```bash
cp .env.example .env                       # set LAST9_ORG and LAST9_REFRESH_TOKEN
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

### Live Last9 MCP Explorer (File-Browser Style)

Browse live Last9 **Services**, **Exceptions**, **Traces**, and **Span Waterfalls** without pasting IDs. Put `LAST9_ORG` (or `LAST9_MCP_URL`) and `LAST9_REFRESH_TOKEN` in `.env` (gitignored) or export them:

```bash
make explore
# or directly:
./rex-block-telemetry explore
```

Navigation inside the explorer matches Rex's file browser:
- `1` / `2`: switch between **Services** and **Exceptions**
- `j` / `k` (or arrows): move selection
- `Enter` (or `l`): drill in (`Services` -> `Traces` -> `Span Waterfall`, or `Exceptions` -> `Service Traces` -> `Span Waterfall`)
- `Backspace` / `h` / `Esc`: go back up one level
- `/` to filter, `c` to clear, `r` to refresh from Last9 MCP, `i` to toggle inspector, `q` to quit

Direct one-shot MCP commands are also available (`./rex-block-telemetry mcp status [--json]`, `mcp trace <trace_id>`, `mcp profile <service> cpu`).

### Two-Way Human <-> Agent Collaboration

While `explore` or `view` is running in one Rex pane, you and a coding agent (Claude Code, Codex, etc.) in the adjacent pane share live telemetry state over per-pane Unix sockets (auto-discovered when one viewer is running, or selectable via `--block <id>` / `--socket <path>`):

1. **Human -> Agent:** Highlight any Service, Exception, Trace, Span, or `.pprof` frame and press **`Option+Cmd+A`** (`Telemetry: Send Selected to Side Agent`) to paste the structured context straight into the adjacent agent pane. Or have the agent pull it directly:
   ```bash
   ./rex-block-telemetry selected
   ./rex-block-telemetry context
   ```
2. **Agent -> Human:** While investigating in the side pane, the agent can navigate your open explorer live so you see the exact service, exception list, trace waterfall, or slow span it found:
   ```bash
   ./rex-block-telemetry focus --view exceptions
   ./rex-block-telemetry focus --service tempo-api
   ./rex-block-telemetry focus --trace <32-char-trace-id> --span <16-char-span-id>
   ```

### Rex `1.1.0-preview.4` Command Palette Integration

Load `rex/telemetry.lua` from `~/.config/rex/init.lua` and run `rex config reload`:

```lua
local tel = dofile("/path/to/rex-telemetry/rex/telemetry.lua")
tel.setup({ repo_dir = "/path/to/rex-telemetry", bin = "/path/to/rex-telemetry/rex-block-telemetry" })
```

This binds **`Option+Cmd+T`** (open the file selected in `com.superlogical.fs.browser`), **`Option+Cmd+A`** (send the currently selected Service / Exception / Trace / Span / pprof frame straight into the adjacent agent pane), and registers seven Command Palette actions:
- `Telemetry: Explore Last9 (Services · Exceptions · Traces)`
- `Telemetry: Send Selected to Side Agent` (`Option+Cmd+A`)
- `Telemetry: View Selected File in Split` (`Option+Cmd+T`)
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
