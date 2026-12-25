# Block API Contract (`io.last9.telemetry`)

Every running instance of `io.last9.telemetry.viewer` or `io.last9.telemetry.explorer` advertises typed methods and events to the Rex server. Coding agents (Claude Code, Codex, Antigravity) and Lua scripts call these methods via `rex block call` or `rex.block:method()` instead of reading terminal text.

## Methods

### `io.last9.telemetry.selection`
Returns whatever the user currently has highlighted in the block.

- **Input:** `{}`
- **Output:**
```json
{
  "kind": "span | trace | log | profile_node | none",
  "source": "/var/log/prod/traces.otlp.json",
  "trace_id": "4bf92f3577b34da6a3ce929d0e0e4736",
  "span": {
    "span_id": "00f067aa0ba902b7",
    "name": "SELECT gift_inventory",
    "service": "checkout-api",
    "duration_ms": 4112.4,
    "status": "ERROR",
    "attributes": {
      "db.system": "postgresql",
      "code.filepath": "checkout/inventory.go",
      "code.lineno": 45
    }
  }
}
```

### `io.last9.telemetry.context`
Returns the block's active view scope so an agent inherits the exact query, service, and time window.

- **Input:** `{}`
- **Output:**
```json
{
  "flavor": "io.last9.telemetry.explorer",
  "view": "traces | logs | metrics | profile",
  "service": "checkout-api",
  "query": "status=ERROR duration>500ms",
  "time_range": {
    "start": "2026-12-24T17:00:00Z",
    "end": "2026-12-24T17:15:00Z"
  },
  "row_count": 1420
}
```

### `io.last9.telemetry.trace_waterfall`
Returns the complete structured span tree for the currently selected trace (or a specified `trace_id`).

- **Input:** `{ "trace_id": "optional-string" }`
- **Output:** `{ "trace_id": "...", "service": "...", "duration_ms": 4180.0, "spans": [ ... ] }`

### `io.last9.telemetry.set_filter`
Updates the block's active query or time range programmatically so an agent can drive the human's live view while investigating.

- **Input:** `{ "query": "service=payments status=ERROR", "view": "traces" }`
- **Output:** `{ "ok": true, "matched_rows": 38 }`

### `io.last9.telemetry.export_artifact`
Prepares a binary transfer of the selected trace, filtered logs, or profile for cross-host copy or Finder drag-and-drop.

- **Input:** `{ "format": "otlp.json | jsonl | pprof" }`
- **Output:** `{ "ticket": "...", "subprotocol": "rex.data.bytes.v1", "filename": "trace-4bf92f35.otlp.json", "bytes": 18432 }`

## Events

Emitted as Rex `block_event` notifications (subscribable via `rex.on` or `rex events`):

- `selection_changed`: `{ "kind": "span", "trace_id": "...", "span_id": "..." }`
- `threshold_breached`: `{ "metric": "p99_ms", "value": 4180, "threshold": 500, "service": "checkout-api" }`
