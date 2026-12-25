-- Rex 1.1.0-preview.4 Lua bridge for rex-telemetry
-- Load from ~/.config/rex/init.lua:
--   local tel = dofile("/Users/nishantmodak/projects/playground/rex-telemetry/rex/telemetry.lua")
--   tel.setup()

local M = {}

local REPO_DIR = "/Users/nishantmodak/projects/playground/rex-telemetry"
local BIN = REPO_DIR .. "/rex-block-telemetry"

local function selected_file_path(ctx)
  local res, err = rex.block.call("com.superlogical.fs", "selected", {})
  if err ~= nil or res == nil or res.items == nil or #res.items == 0 then
    return nil, "Focus a com.superlogical.fs.browser block with a file selected"
  end
  return res.items[1].path, nil
end

function M.open_selected(ctx, floating)
  local path, err = selected_file_path(ctx)
  if path == nil then
    path = rex.ui.input{
      title = "Open Telemetry File (.otlp.json, .jsonl, .pprof)",
      placeholder = REPO_DIR .. "/testdata/sample.otlp.json",
      value = REPO_DIR .. "/testdata/sample.otlp.json",
      confirm = "Open",
    }
    if path == nil or path == "" then return end
  end

  local block = rex.layout.block{
    flavor = "com.superlogical.terminal.shell",
    options = {
      cwd = REPO_DIR,
      command = { BIN, "view", path },
    },
  }

  if floating then
    rex.session.new_layer{
      focus = true,
      layout = block,
    }
  else
    rex.session.new_split{
      direction = "horizontal",
      side = "after",
      ratio = 0.5,
      focus = true,
      layout = block,
    }
  end
end

function M.query_promql()
  local expr = rex.ui.input{
    title = "Last9 / Prometheus Instant Query (PromQL)",
    placeholder = "up",
    confirm = "Run Query",
  }
  if expr == nil or expr == "" then return end

  rex.session.new_split{
    direction = "vertical",
    side = "after",
    ratio = 0.4,
    focus = true,
    layout = rex.layout.block{
      flavor = "com.superlogical.terminal.shell",
      options = {
        cwd = REPO_DIR,
        command = { "sh", "-c", BIN .. " promql " .. string.format("%q", expr) .. "; echo ''; read -n 1 -s -r -p 'Press any key to close...'" },
      },
    },
  }
end

function M.setup(opts)
  opts = opts or {}
  local key = opts.key or "alt+cmd+t"

  rex.action{
    name = "telemetry_open_selected",
    title = "Telemetry: View Selected File in Split",
    run = function(ctx) M.open_selected(ctx, false) end,
  }

  rex.action{
    name = "telemetry_open_floating",
    title = "Telemetry: View Selected File in Floating Layer",
    run = function(ctx) M.open_selected(ctx, true) end,
  }

  rex.action{
    name = "telemetry_promql",
    title = "Telemetry: Run Live PromQL Query…",
    run = function() M.query_promql() end,
  }

  rex.bind(key, "telemetry_open_selected")
end

return M
