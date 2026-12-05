-- rex-web: open web pages and HTML inside Rex panes.
--
-- Installed by `rex-web setup`, which loads it from init.lua. Running setup
-- again replaces this file, so put your own changes in init.lua, after the
-- line that loads it (for example rex.unbind("shift+cmd+o") to drop the key).
--
-- How it works: an action runs on the machine of the client that asks for it
-- (Rex for Mac and Windows) or of the session's server (Rex for iOS), but the
-- page must be drawn on the session's machine, beside its files and
-- programs. So each action starts `rex-web open` in a terminal on the
-- session's server that is never placed on screen. It runs there, opens or
-- reuses the web pane, and exits; the terminal goes with it.

local SHELL = "com.superlogical.terminal.shell"

-- Runs rex-web with args on the session's machine. If rex-web is missing or
-- fails, a small pane below the anchor says why.
local TASK = [[
anchor=$1; shift
if command -v rex-web >/dev/null 2>&1; then
  bin=rex-web
elif [ -x "$HOME/.local/bin/rex-web" ]; then
  bin=$HOME/.local/bin/rex-web
else
  exec rex split -b "$anchor" --split=below --ratio 20 --label rex-web --keep-open -- \
    printf '%s\n' "rex-web isn't installed on $(hostname), where this session runs." \
    'To install it, run this from a machine with the rex-plugins repository:' \
    '  web/scripts/install-host.sh HOST   (HOST as rex hosts lists it)'
fi
out=$("$bin" open --anchor "$anchor" "$@" 2>&1) && exit 0
exec rex split -b "$anchor" --split=below --ratio 20 --label rex-web --keep-open -- printf '%s\n' "$out"
]]

-- The pane an action applies to: the one it was run from, else the focused
-- pane of the session's active window.
local function anchor_of(ctx)
  if ctx.block_id ~= nil then return ctx.block_id end
  local view = rex.session.view{}
  if view == nil then return nil end
  for _, w in ipairs(view.windows or {}) do
    if w.window_id == view.active_window_id then return w.focused_block_id end
  end
  return nil
end

local function run_on_host(ctx, args)
  local anchor = anchor_of(ctx)
  if anchor == nil then error("rex-web: no pane to open beside", 0) end
  local command = { "sh", "-c", TASK, "rex-web-task", anchor }
  for _, a in ipairs(args) do command[#command + 1] = a end
  local _, err = rex.session.new_block{
    flavor = SHELL,
    label = "rex-web-task",
    options = { command = command, exit = { on_completion = true, quick_exit_threshold_ms = 0 } },
  }
  if err ~= nil then error("rex-web: " .. tostring(err), 0) end
end

local function ask(title)
  local text, why = rex.ui.input{
    title = title,
    placeholder = "URL, address, file path or words to search for",
    confirm = "Open",
  }
  if text == nil then
    if why == "cancelled" or why == "timeout" then return nil end
    error("rex-web: no answer (" .. tostring(why) .. ")", 0)
  end
  text = text:gsub("^%s+", ""):gsub("%s+$", "")
  if text == "" then return nil end
  return text
end

local function open_action(name, title, description, extra)
  rex.action{
    name = name,
    title = title,
    description = description,
    category = "Web",
    keywords = "web browser url page html open link kb ladybird",
    args = { url = "string?" },
    run = function(ctx, args)
      local target = args.url or ask(title)
      if target == nil then return end
      local a = { "--focus" }
      for _, e in ipairs(extra) do a[#a + 1] = e end
      a[#a + 1] = "--"
      a[#a + 1] = target
      run_on_host(ctx, a)
    end,
  }
end

open_action("web_open", "Web: Open…",
  "Show a page in this session's web view, or in a new web pane beside this one.", {})
open_action("web_open_pane", "Web: Open in New Pane…",
  "Show a page in a new web pane beside this one.", { "--new" })
open_action("web_open_tab", "Web: Open in New Tab…",
  "Show a page in a new tab of this session.", { "--new", "--where", "tab" })
open_action("web_open_float", "Web: Open in Floating Pane…",
  "Show a page in a floating pane over this tab.", { "--new", "--where", "float", "--size", "85" })

rex.action{
  name = "web_go",
  title = "Web: Go to Web View",
  description = "Focus one of this session's web panes.",
  category = "Web",
  keywords = "web browser switch focus pane kb ladybird",
  run = function(ctx, args)
    local listing, err = rex.session.list_blocks{}
    if listing == nil then error("rex-web: " .. tostring(err), 0) end
    local items = {}
    for _, b in ipairs(listing.blocks or {}) do
      if b.label == "web" and (b.placement == nil or b.placement == "placed") then
        local t = rex.block.call("com.superlogical.terminal", "title", { block_id = b.block_id })
        items[#items + 1] = {
          id = b.block_id,
          title = (t and t.title ~= "" and t.title) or "Web view",
          subtitle = b.block_id,
          icon = "globe",
        }
      end
    end
    if #items == 0 then error("rex-web: this session has no web pane", 0) end
    local chosen = items[1].id
    if #items > 1 then
      chosen = rex.ui.pick{ title = "Web views", items = items }
      if chosen == nil then return end
    end
    rex.session.focus_block{ block_id = chosen }
  end,
}

local windows = package.config:sub(1, 1) == "\\"
rex.bind(windows and "ctrl+shift+o" or "shift+cmd+o", "web_open")
