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

-- Runs rex-web with a subcommand and its args on the session's machine. If
-- rex-web is missing or fails, a small pane below the anchor says why.
local TASK = [[
anchor=$1; shift
if command -v rex-web >/dev/null 2>&1; then
  bin=rex-web
elif [ -x "$HOME/.local/bin/rex-web" ]; then
  bin=$HOME/.local/bin/rex-web
else
  exec rex split -b "$anchor" --split=below --ratio 20 --label rex-web --keep-open -- \
    printf '%s\n' "rex-web isn't installed on $(hostname), where this session runs." \
    'To install it, on your Mac run:  rex-web install HOST   (HOST as rex hosts lists it)' \
    'or see https://github.com/nothumancode/rex-plugins/tree/main/plugins/web#install'
fi
out=$("$bin" "$@" 2>&1) && exit 0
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

-- Runs `rex-web SUBCOMMAND ...` on the session's machine. In args, "@pane"
-- stands for the pane the action applies to.
local function run_on_host(ctx, args)
  local anchor = anchor_of(ctx)
  if anchor == nil then error("rex-web: no pane to act on", 0) end
  local command = { "sh", "-c", TASK, "rex-web-task", anchor }
  for _, a in ipairs(args) do
    if a == "@pane" then a = anchor end
    command[#command + 1] = a
  end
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
    keywords = "web browser url page html open link kb chrome",
    args = { url = "string?" },
    run = function(ctx, args)
      local target = args.url or ask(title)
      if target == nil then return end
      local a = { "open", "--anchor", "@pane", "--focus" }
      for _, e in ipairs(extra) do a[#a + 1] = e end
      if ctx.client_id ~= nil then
        -- On a phone, a new pane goes below.
        a[#a + 1] = "--client"
        a[#a + 1] = ctx.client_id
      end
      a[#a + 1] = "--"
      a[#a + 1] = target
      run_on_host(ctx, a)
    end,
  }
end

open_action("web_open", "Web: Open…",
  "Show a page in a new tab of the web view you are in, or else in a new web pane beside this one.",
  { "--reuse", "focused" })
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
  keywords = "web browser switch focus pane kb",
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

-- Actions on the page in the web view: the one the action is run from, or
-- else the one in the same tab, or else the session's first.
local function page_action(name, title, description, keywords, args)
  rex.action{
    name = name,
    title = title,
    description = description,
    category = "Web",
    keywords = keywords,
    run = function(ctx)
      local a = {}
      for _, x in ipairs(args) do a[#a + 1] = x end
      a[#a + 1] = "-b"
      a[#a + 1] = "@pane"
      if ctx.client_id ~= nil then
        a[#a + 1] = "--client"
        a[#a + 1] = ctx.client_id
      end
      run_on_host(ctx, a)
    end,
  }
end

page_action("web_tab_new", "Web: New Browser Tab",
  "Open a browser tab in the web view, with its address field ready.",
  "web browser tab new open kb", { "tab", "new" })
page_action("web_tab_close", "Web: Close Browser Tab",
  "Close the browser tab the web view shows.",
  "web browser tab close kb", { "tab", "close", "--quit-last" })
page_action("web_tab_next", "Web: Next Browser Tab",
  "Show the web view's next browser tab.",
  "web browser tab next switch kb", { "tab", "next" })
page_action("web_tab_previous", "Web: Previous Browser Tab",
  "Show the web view's previous browser tab.",
  "web browser tab previous switch kb", { "tab", "prev" })
page_action("web_copy_markdown", "Web: Copy Page as Markdown",
  "Copy the page in the web view as Markdown: what it shows, with links and tables.",
  "web browser copy clipboard page markdown md text agent", { "copy", "--md" })
page_action("web_copy_html", "Web: Copy Page as HTML",
  "Copy the page in the web view as one HTML file, with its CSS.",
  "web browser copy clipboard page html source css dom", { "copy", "--html" })
page_action("web_copy_image", "Web: Copy Page as Image",
  "Copy a screenshot of the web view (on another device than the page's, it opens there to copy).",
  "web browser copy clipboard page png image screenshot picture", { "copy", "--png" })

rex.action{
  name = "web_view_mode",
  title = "Web: Mobile or Desktop View…",
  description = "Show pages in the web view as a phone or a computer would get them, or choose by the device viewing it.",
  category = "Web",
  keywords = "web browser mobile desktop phone iphone view mode user agent responsive",
  args = { mode = "string?" },
  run = function(ctx, args)
    local mode = args.mode
    if mode == nil then
      mode = rex.ui.pick{
        title = "Show pages as",
        items = {
          { id = "auto", title = "Automatic", subtitle = "mobile while an iPhone sizes the pane, desktop otherwise" },
          { id = "mobile", title = "Mobile", subtitle = "as a phone gets them" },
          { id = "desktop", title = "Desktop", subtitle = "as a computer gets them" },
        },
      }
      if mode == nil then return end
    end
    run_on_host(ctx, { "mode", mode, "-b", "@pane" })
  end,
}

local windows = package.config:sub(1, 1) == "\\"
rex.bind(windows and "ctrl+shift+o" or "shift+cmd+o", "web_open")

-- Ctrl+T opens a browser tab while a web view has the focus, as in Chrome
-- on Linux and Windows; anywhere else the key goes to the terminal as before.
-- (In the web view kb itself takes Ctrl+W to close a tab, and Ctrl+PageDown
-- and Ctrl+PageUp to switch. Cmd+T and Cmd+W can't be used: the Mac app's
-- menu takes them before any binding.)
local function is_web_view(block_id)
  if block_id == nil then return false end
  local listing = rex.session.list_blocks{}
  for _, b in ipairs((listing and listing.blocks) or {}) do
    if b.block_id == block_id then return b.label == "web" end
  end
  return false
end

rex.bind("ctrl+t", function(ctx)
  local ok, web = pcall(function() return is_web_view(anchor_of(ctx)) end)
  if not (ok and web) then return false end
  return (pcall(run_on_host, ctx, { "tab", "new", "-b", "@pane" }))
end)
