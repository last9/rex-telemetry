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

local function find_adjacent_terminal(session_id, current_block_id)
  local args = {}
  if session_id ~= nil then args.session_id = session_id end
  local view, err = rex.session.view(args)
  if err ~= nil or view == nil or view.windows == nil then
    return nil
  end
  for _, w in ipairs(view.windows) do
    if w.window_id == view.active_window_id and w.blocks ~= nil then
      for _, b in ipairs(w.blocks) do
        if b.block_id ~= current_block_id and b.creator_name == "com.superlogical.terminal" then
          return b.block_id
        end
      end
    end
  end
  return nil
end

function M.send_selected_to_agent(ctx, opts)
  local _, bin = resolve_paths(opts)
  local out, err = rex.exec({ bin, "selected" })
  if err ~= nil then
    return
  end
  local text = type(out) == "table" and (out.stdout or "") or tostring(out or "")
  text = text:gsub("^%s+", ""):gsub("%s+$", "")
  if text == "" then return end

  local target = find_adjacent_terminal(ctx and ctx.session_id, ctx and ctx.block_id)
  if target == nil then
    local split, serr = rex.session.new_split{
      direction = "horizontal",
      side = "after",
      ratio = 0.5,
      focus = true,
      layout = rex.layout.block{ flavor = "com.superlogical.terminal.shell" },
    }
    if serr ~= nil or split == nil then return end
    target = split.block_ids[1]
  end

  local prompt = "Investigate this telemetry item selected in rex-telemetry:\n" .. text
  rex.block.call("com.superlogical.terminal", "input", {
    block_id = target,
    parts = { { paste = prompt } },
  })
  rex.session.focus_block{ block_id = target }
end

function M.setup(opts)
  opts = opts or {}
  local key = opts.key or "alt+cmd+t"
  local agent_key = opts.agent_key or "alt+cmd+a"

  rex.action{
    name = "telemetry_explore",
    title = "Telemetry: Explore Last9 (Services · Exceptions · Traces)",
    run = function() M.open_explorer(opts) end,
  }

  rex.action{
    name = "telemetry_send_to_agent",
    title = "Telemetry: Send Selected to Side Agent",
    run = function(ctx) M.send_selected_to_agent(ctx, opts) end,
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
  rex.bind(agent_key, "telemetry_send_to_agent")
end

return M
