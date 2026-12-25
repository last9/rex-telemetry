-- Rex 1.1.0-preview.4 Lua bridge for rex-telemetry
-- Load from ~/.config/rex/init.lua:
--   local tel = dofile(os.getenv("HOME") .. "/path/to/rex-telemetry/rex/telemetry.lua")
--   tel.setup({ bin = "rex-block-telemetry" })

local M = {}

local function resolve_paths(opts)
  opts = opts or {}
  local repo_dir = opts.repo_dir or "."
  local bin = opts.bin or "rex-block-telemetry"
  return repo_dir, bin
end

local function selected_file_path()
  local res, err = rex.block.call("com.superlogical.fs", "selected", {})
  if err ~= nil or res == nil or res.items == nil or #res.items == 0 then
    return nil
  end
  return res.items[1].path
end

function M.open_selected(opts, floating)
  local repo_dir, bin = resolve_paths(opts)
  local path = selected_file_path()
  if path == nil then
    path = rex.ui.input{
      title = "Open Telemetry File (.otlp.json, .jsonl, .pprof)",
      placeholder = "testdata/sample.otlp.json",
      confirm = "Open",
    }
    if path == nil or path == "" then return end
  end

  local block = rex.layout.block{
    flavor = "com.superlogical.terminal.shell",
    options = {
      cwd = repo_dir,
      command = { bin, "view", path },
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

function M.query_promql(opts)
  local repo_dir, bin = resolve_paths(opts)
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
        cwd = repo_dir,
        command = { "sh", "-c", bin .. " promql " .. string.format("%q", expr) .. "; echo ''; read -n 1 -s -r -p 'Press any key to close...'" },
      },
    },
  }
end

function M.inspect_mcp_trace(opts)
  local repo_dir, bin = resolve_paths(opts)
  local trace_id = rex.ui.input{
    title = "Last9 MCP: Open Live Trace Waterfall",
    placeholder = "32-char hex trace_id",
    confirm = "Open Trace",
  }
  if trace_id == nil or trace_id == "" then return end

  rex.session.new_split{
    direction = "horizontal",
    side = "after",
    ratio = 0.5,
    focus = true,
    layout = rex.layout.block{
      flavor = "com.superlogical.terminal.shell",
      options = {
        cwd = repo_dir,
        command = { bin, "mcp", "trace", trace_id },
      },
    },
  }
end

function M.inspect_mcp_profile(opts)
  local repo_dir, bin = resolve_paths(opts)
  local svc = rex.ui.input{
    title = "Last9 MCP: Open Live Continuous Profile",
    placeholder = "service_name",
    confirm = "Open Profile",
  }
  if svc == nil or svc == "" then return end

  rex.session.new_split{
    direction = "horizontal",
    side = "after",
    ratio = 0.5,
    focus = true,
    layout = rex.layout.block{
      flavor = "com.superlogical.terminal.shell",
      options = {
        cwd = repo_dir,
        command = { bin, "mcp", "profile", svc, "cpu" },
      },
    },
  }
end

function M.open_explorer(opts)
  local repo_dir, bin = resolve_paths(opts)
  rex.session.new_split{
    direction = "horizontal",
    side = "after",
    ratio = 0.55,
    focus = true,
    layout = rex.layout.block{
      flavor = "com.superlogical.terminal.shell",
      options = {
        cwd = repo_dir,
        command = { bin, "explore" },
      },
    },
  }
end

function M.setup(opts)
  opts = opts or {}
  local key = opts.key or "alt+cmd+t"

  rex.action{
    name = "telemetry_explore",
    title = "Telemetry: Explore Last9 (Services · Exceptions · Traces)",
    run = function() M.open_explorer(opts) end,
  }

  rex.action{
    name = "telemetry_open_selected",
    title = "Telemetry: View Selected File in Split",
    run = function() M.open_selected(opts, false) end,
  }

  rex.action{
    name = "telemetry_open_floating",
    title = "Telemetry: View Selected File in Floating Layer",
    run = function() M.open_selected(opts, true) end,
  }

  rex.action{
    name = "telemetry_mcp_trace",
    title = "Telemetry: Open Live Last9 Trace (MCP)…",
    run = function() M.inspect_mcp_trace(opts) end,
  }

  rex.action{
    name = "telemetry_mcp_profile",
    title = "Telemetry: Open Live Last9 Profile (MCP)…",
    run = function() M.inspect_mcp_profile(opts) end,
  }

  rex.action{
    name = "telemetry_promql",
    title = "Telemetry: Run Live PromQL Query…",
    run = function() M.query_promql(opts) end,
  }

  rex.bind(key, "telemetry_open_selected")
end

return M
