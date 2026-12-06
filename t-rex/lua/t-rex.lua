-- t-rex: rewrite what you just typed, in place.
--
-- Installed by `t-rex install`, which writes the path of the t-rex binary below
-- and loads this file from init.lua. Installing again replaces this file,
-- so put your own changes in init.lua, after the line that loads it (for
-- example rex.bind("f6", "t_rex_as_sql") for a key of your own).
--
-- Type a request, notes or a rough prompt, then press {{KEY_HINT}}: t-rex takes
-- the text before the cursor, a model rewrites it for the mode (picked from
-- what the pane runs: a command in a shell, a prompt in an agent, SQL in a
-- database shell), and the result replaces your text once you approve it.
-- In a program t-rex can't read the line of, the first press marks where
-- your text starts and the second rewrites from there to the cursor. Every
-- action is in the command palette under "T-Rex", so it works from Rex for
-- iOS too.
--
-- Where things run: Rex for Mac and Windows run these actions on their own
-- machine, even for a session on another server; Rex for iOS runs them on
-- the session's server. A floating pane opens in the session, so it is only
-- used when the session is on the machine running the action; otherwise the
-- command palette shows the result.

local BIN = [==[{{T_REX_BIN}}]==]
local SHELL = "com.superlogical.terminal.shell"
local KEY_HINT = "{{KEY_HINT}}"
local CATEGORY = "T-Rex"

local manage_modes -- defined below

local function exec(args, opts)
  local argv = { BIN }
  for _, a in ipairs(args) do argv[#argv + 1] = a end
  local r, err = rex.exec(argv, opts or { timeout = 10 })
  if r == nil then error("T-Rex: " .. tostring(err), 0) end
  return r
end

-- The JSON a command printed; an error if it failed.
local function decoded(r)
  local v = r.stdout ~= "" and rex.json.decode(r.stdout) or nil
  if v ~= nil and v.ok == false then error("T-Rex: " .. tostring(v.error), 0) end
  if not r.ok and v == nil then
    local msg = r.stderr ~= "" and r.stderr or r.stdout
    error("T-Rex: " .. msg:gsub("^t%-rex: ", ""), 0)
  end
  if v == nil then error("T-Rex: unexpected output: " .. tostring(r.stdout), 0) end
  return v
end

-- The pane an action applies to: the one it was run from, else the focused
-- pane of the session's active window.
local function target_of(ctx)
  if ctx.block_id ~= nil then return ctx.block_id end
  local view = rex.session.view{}
  if view == nil then return nil end
  for _, w in ipairs(view.windows or {}) do
    if w.window_id == view.active_window_id then return w.focused_block_id end
  end
  return nil
end

local function pane_args(ctx, target, args)
  args[#args + 1] = "--block"; args[#args + 1] = target
  args[#args + 1] = "--session"; args[#args + 1] = ctx.session_id
  if ctx.server ~= nil then args[#args + 1] = "--server"; args[#args + 1] = ctx.server end
  return args
end

-- Floating panes run in the session, so only when it is on this machine.
local function here(ctx) return ctx.server == nil end

local function float(argv, opts)
  opts = opts or {}
  local bounds = opts.bounds or { 0.1, 0.1, 0.8, 0.8 }
  local r, err = rex.session.new_layer{
    bounds = bounds,
    focus = not opts.quiet,
    layout = { block = { flavor = SHELL, label = opts.label or "T-Rex", options = {
      command = argv, shell = opts.shell,
      exit = { on_completion = true, quick_exit_threshold_ms = 0 },
    } } },
  }
  if err ~= nil then error("T-Rex: " .. tostring(err), 0) end
  return r
end

-- A bar at the top of the window, in colour, that doesn't take the
-- keyboard: a notice, or a spinner while the model works.
local NOTICE = { 0.25, 0.012, 0.5, 0.05 }

-- The bar for a session on another server, which may not have t-rex: sh.
local function sh_bar(text, seconds)
  local script = "printf '\\033[2J\\033[?25l\\033[H\\033[46;30;1m   T-Rex  %s   \\033[0m' \"$1\"; sleep " .. seconds
  return { "/bin/sh", "-c", script, "t-rex", text }
end

local function notice(ctx, text)
  local argv = here(ctx) and { BIN, "notice", "--seconds", "2.5", text } or sh_bar(text, 2.5)
  pcall(float, argv, { quiet = true, bounds = NOTICE, shell = "none" })
end

-- Shows the spinner bar until busy_stop. Here, t-rex draws it and also
-- stops by itself when its file is gone; elsewhere sh draws it.
local function busy_start(ctx, text)
  local b = {}
  local argv
  if here(ctx) then
    b.path = os.tmpname()
    local f = io.open(b.path, "w")
    if f ~= nil then f:close() end
    argv = { BIN, "notice", "--while", b.path, text }
  else
    argv = sh_bar(text, 120)
  end
  local ok, r = pcall(float, argv, { quiet = true, bounds = NOTICE, shell = "none" })
  if ok and r ~= nil then b.layer = r.layer_id end
  return b
end

local function busy_stop(b)
  if b == nil then return end
  if b.path ~= nil then os.remove(b.path) end
  if b.layer ~= nil then pcall(rex.session.close_layer, { layer_id = b.layer }) end
end

-- Runs a t-rex command in a floating pane, which stays open until Return
-- is pressed. It starts through the login shell's environment, so $EDITOR
-- and the like are set.
local function show(ctx, args, label)
  if not here(ctx) then
    local r = exec(args, { timeout = 60 })
    rex.ui.pick{ title = label, items = { { id = "ok", title = (r.stdout ~= "" and r.stdout or r.stderr):sub(1, 400) } } }
    return
  end
  local argv = { BIN, "--pause" }
  for _, a in ipairs(args) do argv[#argv + 1] = a end
  float(argv, { label = label })
end

local function reload_later()
  rex.exec.start({ BIN, "rex-reload", "--delay", "400ms" }, { detach = true })
end

local function modes()
  local r = rex.exec({ BIN, "modes", "list", "--json" }, { timeout = 5 })
  if r == nil or not r.ok then return nil end
  return rex.json.decode(r.stdout)
end

local function mode_items(list, opts)
  opts = opts or {}
  local items = {}
  if opts.auto then
    items[#items + 1] = { id = "auto", title = "Auto", icon = "gear",
      subtitle = "From what the pane runs: command in a shell, prompt in an agent, SQL in a database",
      detail = list.default == "auto" and "default" or nil }
  end
  for i, m in ipairs(list.modes or {}) do
    if m.name ~= opts.skip then
      items[#items + 1] = {
        id = (opts.prefix or "") .. m.name, title = (opts.label or "") .. m.title, subtitle = m.description,
        icon = m.icon ~= "" and m.icon or nil,
        detail = (m.name == list.default and "default") or nil,
      }
    end
  end
  return items
end

-- The number of characters in s (Lua 5.1 counts bytes).
local function chars(s)
  local _, n = s:gsub("[^\128-\191]", "")
  return n
end

local function one_line(s, n)
  s = s:gsub("\n", " ↵ ")
  if chars(s) > n then
    local cut = 0
    for i = 1, #s do
      if s:byte(i) < 128 or s:byte(i) >= 192 then
        cut = cut + 1
        if cut > n then s = s:sub(1, i - 1) .. "…"; break end
      end
    end
  end
  return s
end

-- The text as rows of about n characters, broken between words, so a
-- palette shows all of it.
local function rows_of(s, n)
  local rows = {}
  for para in (s .. "\n"):gmatch("(.-)\n") do
    local row = ""
    for word in para:gmatch("%S+") do
      if row ~= "" and chars(row) + 1 + chars(word) > n then
        rows[#rows + 1] = row
        row = word
      else
        row = row == "" and word or (row .. " " .. word)
      end
    end
    rows[#rows + 1] = row
  end
  return rows
end

-- Where the preview opens: smaller for a short result.
local function preview_bounds(out)
  local size = #(out.result or "") + #(out.original or "")
  if not out.multiline and size < 400 then return { 0.12, 0.25, 0.76, 0.42 } end
  return { 0.08, 0.08, 0.84, 0.84 }
end

-- Asks what to do with a waiting rewrite: replace, edit, another mode, or
-- keep yours. When the session is on this machine (always so in Rex for
-- iOS), a floating pane shows all of yours and all of the result, and
-- scrolls; otherwise the palette lists the result a row at a time.
local function review(ctx, target, out)
  while true do
    if here(ctx) then
      float(pane_args(ctx, target, { BIN, "preview" }), { label = "T-Rex", bounds = preview_bounds(out) })
      return
    end
    local items = {}
    for i, row in ipairs(rows_of(out.result, 70)) do
      items[#items + 1] = { id = "replace:" .. i, title = row ~= "" and row or " ", icon = i == 1 and "plus" or nil }
    end
    items[#items + 1] = { id = "replace", title = "Replace yours with this", icon = "plus",
      subtitle = "Yours: " .. one_line(out.original, 100) }
    items[#items + 1] = { id = "edit", title = "Edit, then replace…", icon = "document" }
    local list = modes() or { modes = {} }
    for _, it in ipairs(mode_items(list, { skip = out.mode, prefix = "mode:", label = "As " })) do
      items[#items + 1] = it
    end
    items[#items + 1] = { id = "keep", title = "Keep mine", icon = "clock" }
    local choice = rex.ui.pick{
      title = "T-Rex · " .. (out.title or out.mode) .. ": Enter replaces your text",
      placeholder = "Filter, or choose what to do",
      items = items, timeout = 900,
    }
    if choice == nil or choice == "keep" then
      exec(pane_args(ctx, target, { "cancel" }))
      return
    end
    if choice == "replace" or choice:sub(1, 8) == "replace:" then
      decoded(exec(pane_args(ctx, target, { "apply", "--json" }), { timeout = 30 }))
      return
    end
    if choice == "edit" then
      local text = rex.ui.input{ title = "Edit, then replace", value = out.result, confirm = "Replace", timeout = 1800 }
      if text == nil then
        exec(pane_args(ctx, target, { "cancel" }))
        return
      end
      decoded(exec(pane_args(ctx, target, { "apply", "--json", "--stdin" }), { stdin = text, timeout = 30 }))
      return
    end
    local mode = choice:sub(6)
    local busy = busy_start(ctx, "rewriting as " .. mode .. "…")
    local ok, res = pcall(function()
      return decoded(exec(pane_args(ctx, target, { "again", "--json", "--mode", mode }), { timeout = 120 }))
    end)
    busy_stop(busy)
    if not ok then error(res, 0) end
    out = res
  end
end

-- Rewrites the text before the cursor in mode (nil for the default).
local function rewrite(ctx, mode)
  local target = target_of(ctx)
  if target == nil then error("T-Rex: no pane to rewrite in", 0) end
  local args = pane_args(ctx, target, { "rewrite", "--json" })
  if mode ~= nil then args[#args + 1] = "--mode"; args[#args + 1] = mode end
  local busy = busy_start(ctx, "rewriting what you typed…")
  local ok, out = pcall(function() return decoded(exec(args, { timeout = 120 })) end)
  busy_stop(busy)
  if not ok then error(out, 0) end
  if out.marked then
    notice(ctx, "Marked: type your text, then press " .. KEY_HINT .. " again")
    return
  end
  if out.applied then return end
  review(ctx, target, out)
end

rex.action{
  name = "t_rex", title = "Rewrite What I Typed", category = CATEGORY,
  description = "Rewrite the text before the cursor for this pane: a command, a prompt, SQL… and replace it.",
  keywords = "rewrite transform text command prompt sql email improve fix trex t-rex",
  args = { mode = "string?" },
  run = function(ctx, args) rewrite(ctx, args.mode) end,
}

rex.action{
  name = "t_rex_pick", title = "Rewrite As…", category = CATEGORY,
  description = "Choose a mode, then rewrite the text before the cursor with it.",
  keywords = "rewrite transform mode command prompt sql email me generic trex t-rex",
  run = function(ctx, args)
    local list = modes()
    if list == nil then error("T-Rex: cannot list modes; run `t-rex doctor`", 0) end
    local items = mode_items(list, { auto = true })
    items[#items + 1] = { id = "@manage", title = "Manage modes…", icon = "gear" }
    local choice = rex.ui.pick{ title = "Rewrite as", placeholder = "Mode", items = items }
    if choice == nil then return end
    if choice == "@manage" then return manage_modes(ctx) end
    rewrite(ctx, choice ~= "auto" and choice or nil)
  end,
}

rex.action{
  name = "t_rex_undo", title = "Undo Last Rewrite", category = CATEGORY,
  description = "Put back the text the last rewrite in this pane replaced.",
  keywords = "rewrite undo revert restore trex t-rex",
  run = function(ctx, args)
    local target = target_of(ctx)
    decoded(exec(pane_args(ctx, target, { "undo", "--json" }), { timeout = 30 }))
  end,
}

rex.action{
  name = "t_rex_cancel", title = "Forget the Mark", category = CATEGORY,
  description = "Forget where a first press marked the start of your text, and any rewrite waiting here.",
  keywords = "rewrite mark cancel clear trex t-rex",
  run = function(ctx, args)
    local target = target_of(ctx)
    exec(pane_args(ctx, target, { "cancel" }))
  end,
}

-- Text from the palette, typed or spoken with the keyboard's microphone
-- (Rex for iOS), rewritten for the mode and pasted at the cursor.
local function palette_text(ctx, mode)
  local target = target_of(ctx)
  if target == nil then error("T-Rex: no pane to write into", 0) end
  local text = rex.ui.input{
    title = "Write, or dictate with the keyboard",
    placeholder = "What you want: t-rex rewrites it for this pane",
    confirm = "Rewrite and insert", timeout = 1800,
  }
  if text == nil or text:match("^%s*$") then return end
  local args = pane_args(ctx, target, { "text", "--json", "--deliver" })
  if mode ~= nil then args[#args + 1] = "--mode"; args[#args + 1] = mode end
  local busy = busy_start(ctx, "rewriting what you typed…")
  local ok, err = pcall(function() decoded(exec(args, { stdin = text, timeout = 120 })) end)
  busy_stop(busy)
  if not ok then error(err, 0) end
end

rex.action{
  name = "t_rex_text", title = "Write in the Palette…", category = CATEGORY,
  description = "Type, or dictate with your keyboard's microphone, and insert it rewritten for this pane.",
  keywords = "rewrite write dictate keyboard ios iphone ipad palette text trex t-rex",
  args = { mode = "string?" },
  run = function(ctx, args) palette_text(ctx, args.mode) end,
}

local function new_mode(ctx)
  local name = rex.ui.input{
    title = "New mode: name", placeholder = "lowercase, such as standup or slack",
    confirm = "Next",
  }
  if name == nil or name == "" then return end
  local describe = rex.ui.input{
    title = "What should " .. name .. " mode do?",
    placeholder = "Turn my notes into a Slack message, casual, with bullet points…",
    confirm = "Write the mode",
  }
  if describe == nil then return end
  local args = { "modes", "new", name }
  if describe ~= "" then
    args[#args + 1] = "--describe"; args[#args + 1] = describe
  else
    args[#args + 1] = "--edit"
  end
  show(ctx, args, "New mode")
  reload_later()
end

manage_modes = function(ctx)
  local list = modes()
  if list == nil then error("T-Rex: cannot list modes", 0) end
  local items = { { id = "@new", title = "New mode…", icon = "plus", subtitle = "Describe it and a model writes it, or write it yourself" } }
  for _, it in ipairs(mode_items(list)) do items[#items + 1] = it end
  local choice = rex.ui.pick{ title = "Modes", items = items }
  if choice == nil then return end
  if choice == "@new" then return new_mode(ctx) end
  local mode
  for _, m in ipairs(list.modes) do if m.name == choice then mode = m end end
  local actions = {
    { id = "edit", title = "Edit instructions", icon = "document" },
    { id = "default", title = "Make it the default", icon = "star" },
    { id = "copy", title = "Copy to a new mode…", icon = "plus" },
  }
  if mode.builtin then
    if mode.custom then actions[#actions + 1] = { id = "reset", title = "Reset to built-in", icon = "clock" } end
    actions[#actions + 1] = { id = "rm", title = "Hide", icon = "gear" }
  else
    actions[#actions + 1] = { id = "rename", title = "Rename…", icon = "tag" }
    actions[#actions + 1] = { id = "rm", title = "Delete", icon = "gear" }
  end
  local what = rex.ui.pick{ title = mode.title .. " mode", items = actions }
  if what == nil then return end
  if what == "edit" then
    show(ctx, { "modes", "edit", choice }, "Edit " .. mode.title)
  elseif what == "default" then
    decoded(exec({ "modes", "default", choice, "--json" }))
  elseif what == "copy" then
    local name = rex.ui.input{ title = "Name for the copy", placeholder = "lowercase", confirm = "Copy and edit" }
    if name == nil or name == "" then return end
    show(ctx, { "modes", "new", name, "--from", choice, "--edit" }, "New mode")
    reload_later()
  elseif what == "rename" then
    local name = rex.ui.input{ title = "Rename " .. choice .. " to", value = choice, confirm = "Rename" }
    if name == nil or name == "" or name == choice then return end
    decoded(exec({ "modes", "rename", choice, name, "--json" }))
    reload_later()
  elseif what == "reset" then
    decoded(exec({ "modes", "reset", choice, "--json" }))
  elseif what == "rm" then
    decoded(exec({ "modes", "rm", choice, "--json" }))
    reload_later()
  end
end

rex.action{
  name = "t_rex_modes", title = "Manage Modes…", category = CATEGORY,
  description = "Create, edit, rename, delete or reset modes (shared with dictation), and set the default.",
  keywords = "rewrite mode new create edit delete trex t-rex",
  run = function(ctx, args) manage_modes(ctx) end,
}

rex.action{
  name = "t_rex_learn", title = "Learn My Writing Style…", category = CATEGORY,
  description = "Give the me mode samples of your writing; a model studies them and writes your style profile.",
  keywords = "rewrite me style voice tone learn samples trex t-rex",
  run = function(ctx, args)
    local paths = rex.ui.input{
      title = "Writing samples",
      placeholder = "Files, folders or globs: ~/Documents/emails ~/notes/*.md",
      confirm = "Learn",
    }
    if paths == nil or paths == "" then return end
    show(ctx, { "me", "learn", paths }, "Learn my style")
  end,
}

-- Model and providers: which model rewrites, through which provider, and
-- each provider's base URL and key. Keys go in the system keychain, typed
-- in a floating pane that doesn't show them when the session is here.

local function key_label(p)
  if p.managed then return "no key needed" end
  if p.key == "" then return "no key" end
  return "key " .. p.key_label
end

-- Runs a providers command. Its message shows in the bar; an error shows
-- in full, in a menu, and the providers menu then carries on.
local function providers_cmd(ctx, args, opts)
  local busy = opts and opts.busy and busy_start(ctx, opts.busy) or nil
  local ok, out = pcall(function()
    return decoded(exec(args, { timeout = (opts and opts.timeout) or 15, stdin = opts and opts.stdin }))
  end)
  busy_stop(busy)
  if not ok then
    local items = {}
    for i, row in ipairs(rows_of(tostring(out):gsub("^T%-Rex: ", ""), 70)) do
      items[#items + 1] = { id = "row" .. i, title = row }
    end
    rex.ui.pick{ title = "That didn't work", items = items }
    return nil
  end
  if out.message ~= nil then notice(ctx, out.message) end
  return out
end

-- Returns true when the key is typed in a floating pane, which saves it
-- after the action has returned.
local function enter_key(ctx, name)
  if here(ctx) then
    float({ BIN, "--pause", "providers", "key", name }, { label = "T-Rex: API key", bounds = { 0.2, 0.3, 0.6, 0.22 } })
    return true
  end
  local key = rex.ui.input{
    title = "API key for " .. name .. " (it shows as you type)",
    placeholder = "Paste the key", confirm = "Save in the keychain", timeout = 600,
  }
  if key == nil or key:match("^%s*$") then return false end
  providers_cmd(ctx, { "providers", "key", name, "--stdin", "--json" }, { stdin = key })
  return false
end

local function ask_model(ctx, provider, current)
  local m = rex.ui.input{
    title = "Model, as " .. provider .. " names it",
    placeholder = "gpt-6.2-sol, or openai/gpt-6.2-sol on OpenRouter",
    value = current, confirm = "Use this model",
  }
  if m == nil or m:match("^%s*$") then return nil end
  return m:match("^%s*(.-)%s*$")
end

local function provider_menu(ctx, info, p)
  local items = {}
  if not p.rewrites then
    items[#items + 1] = { id = "use", title = "Rewrite with " .. p.name, icon = "star", subtitle = "Then choose the model" }
  end
  items[#items + 1] = { id = "key", icon = "tag",
    title = p.key == "saved" and "Replace the saved key…" or "Save an API key…",
    subtitle = "Now: " .. key_label(p) }
  if p.key == "saved" then
    items[#items + 1] = { id = "forget", title = "Remove the saved key", icon = "gear",
      subtitle = "fnox and the environment are not touched" }
  end
  items[#items + 1] = { id = "url", title = "Change the base URL…", icon = "link", subtitle = p.base_url }
  items[#items + 1] = { id = "test", title = "Test it", icon = "terminal", subtitle = "Send the model a one-word request" }
  if p.custom and p.builtin then
    items[#items + 1] = { id = "rm", title = "Reset to its built-in settings", icon = "clock" }
  elseif not p.builtin then
    items[#items + 1] = { id = "rm", title = "Remove this provider", icon = "gear" }
  end
  local what = rex.ui.pick{ title = p.name, items = items }
  if what == nil then return end
  if what == "use" then
    local m = ask_model(ctx, p.name, info.llm.model)
    if m == nil then return end
    providers_cmd(ctx, { "providers", "use", p.name, m, "--json" })
  elseif what == "key" then
    return enter_key(ctx, p.name)
  elseif what == "forget" then
    providers_cmd(ctx, { "providers", "forget", p.name, "--json" })
  elseif what == "url" then
    local url = rex.ui.input{ title = "Base URL for " .. p.name, value = p.base_url, confirm = "Save" }
    if url == nil or url:match("^%s*$") then return end
    providers_cmd(ctx, { "providers", "add", p.name, url, "--json" })
  elseif what == "test" then
    local args = { "providers", "test", p.name, "--json" }
    if not p.rewrites then args[#args + 1] = "--model"; args[#args + 1] = info.llm.model end
    providers_cmd(ctx, args, { busy = "testing " .. p.name .. "…", timeout = 25 })
  elseif what == "rm" then
    providers_cmd(ctx, { "providers", "rm", p.name, "--json" })
  end
end

local function add_provider(ctx)
  local name = rex.ui.input{ title = "New provider: a short name", placeholder = "lowercase, such as groq or work", confirm = "Next" }
  if name == nil or name:match("^%s*$") then return end
  name = name:match("^%s*(.-)%s*$")
  local url = rex.ui.input{
    title = "Base URL for " .. name .. " (OpenAI-compatible)",
    placeholder = "https://api.groq.com/openai/v1", confirm = "Add",
  }
  if url == nil or url:match("^%s*$") then return end
  providers_cmd(ctx, { "providers", "add", name, url, "--json" })
  return enter_key(ctx, name)
end

local function providers_menu(ctx)
  while true do
    local info = decoded(exec({ "providers", "list", "--json" }, { timeout = 15 }))
    local effort = info.llm.reasoning_effort ~= "" and info.llm.reasoning_effort or "default"
    local items = {
      { id = "@model", title = "Model: " .. info.llm.model, icon = "code",
        subtitle = "The model that rewrites, from " .. info.llm.provider, detail = "change" },
      { id = "@effort", title = "Reasoning effort: " .. effort, icon = "gear",
        subtitle = "Lower is faster", detail = "change" },
    }
    for _, p in ipairs(info.providers or {}) do
      items[#items + 1] = {
        id = "p:" .. p.name, title = p.name, icon = "server",
        subtitle = p.base_url .. " · " .. key_label(p),
        detail = p.rewrites and "in use" or nil,
      }
    end
    items[#items + 1] = { id = "@add", title = "Add a provider…", icon = "plus", subtitle = "Any OpenAI-compatible API" }
    items[#items + 1] = { id = "@test", title = "Test the model", icon = "terminal",
      subtitle = info.llm.model .. " via " .. info.llm.provider }
    local choice = rex.ui.pick{ title = "Model and providers", placeholder = "Filter", items = items }
    if choice == nil then return end
    if choice == "@model" then
      local m = ask_model(ctx, info.llm.provider, info.llm.model)
      if m ~= nil then providers_cmd(ctx, { "providers", "model", m, "--json" }) end
    elseif choice == "@effort" then
      local levels = {}
      for _, l in ipairs({ "none", "minimal", "low", "medium", "high" }) do
        levels[#levels + 1] = { id = l, title = l, detail = l == effort and "now" or nil }
      end
      levels[#levels + 1] = { id = "default", title = "The default", detail = effort == "default" and "now" or nil }
      local l = rex.ui.pick{ title = "Reasoning effort", items = levels }
      if l ~= nil then providers_cmd(ctx, { "providers", "effort", l, "--json" }) end
    elseif choice == "@add" then
      if add_provider(ctx) then return end
    elseif choice == "@test" then
      providers_cmd(ctx, { "providers", "test", "--json" }, { busy = "testing " .. info.llm.model .. "…", timeout = 25 })
    else
      for _, p in ipairs(info.providers or {}) do
        -- A key typed in a floating pane is saved after this returns,
        -- so the menu closes rather than show the key as missing.
        if "p:" .. p.name == choice and provider_menu(ctx, info, p) then return end
      end
    end
  end
end

rex.action{
  name = "t_rex_providers", title = "Model and Providers…", category = CATEGORY,
  description = "Choose the model that rewrites and its provider; add providers, and save, replace or remove their API keys.",
  keywords = "model provider llm openai openrouter vercel api key base url credentials settings trex t-rex",
  run = function(ctx, args) providers_menu(ctx) end,
}

rex.action{
  name = "t_rex_history", title = "Show History", category = CATEGORY,
  keywords = "rewrite history log recent trex t-rex",
  run = function(ctx, args) show(ctx, { "history", "-n", "25" }, "T-Rex history") end,
}

rex.action{
  name = "t_rex_doctor", title = "Check Setup", category = CATEGORY,
  keywords = "rewrite doctor setup keys providers trex t-rex",
  run = function(ctx, args) show(ctx, { "doctor" }, "T-Rex setup") end,
}

-- One action per mode, such as "Rewrite as SQL", to find in the
-- palette or bind to a key: rex.bind("f6", "t_rex_as_sql").
do
  local list = modes()
  for _, m in ipairs((list and list.modes) or {}) do
    rex.action{
      name = "t_rex_as_" .. m.name, title = "Rewrite as " .. m.title, category = CATEGORY,
      description = m.description,
      keywords = "rewrite transform mode trex t-rex " .. m.name,
      run = function(ctx, args) rewrite(ctx, m.name) end,
    }
  end
end

rex.bind("{{KEY_REWRITE}}", "t_rex")
rex.bind("{{KEY_PICK}}", "t_rex_pick")
