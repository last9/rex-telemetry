# Rex `1.1.0-preview.4` (API Rev 69) Block Conventions

Extracted directly from `Rex.app 1.0.3 (build 2524)` / `rex 1.1.0-preview.4` (`api_revision: 69`).

## Built-In Non-Terminal Creators in `1.1.0-preview.4`

1. **`com.superlogical.fs`** (`com.superlogical.fs.browser`, `com.superlogical.fs.fs`)
   - Methods: `selected`, `open_entry`, `drag`, `drop`, `filter`, `clear_filter`, `enter_folder`, `go_home`, `go_parent`, `go_to`, `reload`, `rename`, `copy_path`, `copy_folder_path`, `toggle_hidden`, `shortcuts`, `select_first/last/next/previous`, `page_up/down`, `download_begin`, `upload_begin`, `close`.
2. **`com.superlogical.viewer`** (`com.superlogical.viewer.file`)
   - Methods: `open`, `open_entry`, `drop`, `show_view`, `next_view`, `previous_view`, `filter`, `clear_filter`, `toggle_inspector`, `toggle_navigator`, `toggle_header`, `toggle_hex`, `toggle_line_numbers`, `toggle_wrap`, `scroll_*`, `select_*`, `reload`, `shortcuts`, `close`.
3. **`com.superlogical.audio`** (`com.superlogical.audio.microphone`, `com.superlogical.audio.speaker`)
   - Methods: `status`.
4. **`com.superlogical.terminal`** (`com.superlogical.terminal.shell`)
   - Also gained `drop` and `input` in rev 69.

## Key Protocol Conventions for `io.last9.telemetry`

1. **Method Naming Alignment:**
   - Use `selected` (returning `{ "items": [...] }`) instead of a singular object so multi-select stays backwards-compatible.
   - Use `filter` / `clear_filter` (with `"action": { "title": "...", "description": "..." }`) so Rex surfaces them natively in the Command Palette and keymap.
   - Use `show_view` / `next_view` / `previous_view` for switching between `traces`, `logs`, `metrics`, and `profile` views.
   - Use `toggle_inspector` for showing/hiding span attributes or log JSON details.

2. **Native Drag & Drop (`drag` / `drop`) Without Temp Files:**
   - `drop` accepts `{ "at": { "x": col, "y": row }, "items": [...] }`.
   - Items support `kind: "file" | "directory" | "data"`, `name`, `mime`, `size`, optional inline base64 `data` (up to 64 KiB total), and `ref` (for streaming larger payloads over `data.connect` / `rex.data.bytes.v1`).
   - Target `drop` replies with `{ "send": [{ "item": 0, "ref": "<target-ref>" }] }` for any item whose bytes it wants streamed.
   - This lets `io.last9.telemetry` drag structured OTLP JSON (`kind: "data"`, `mime: "application/json"`) directly into coding agents, viewers, or Finder without writing temp files.
