-- rex-dictate: voice dictation for Rex.
--
-- Installed by `rex-dictate install`, which writes the path of the rex-dictate
-- binary below and loads this file from init.lua. Installing again
-- replaces this file, so put your own changes in init.lua, after the line
-- that loads it (for example rex.bind("f5", "dictate") for another key).
--
-- How it works: {{KEY_HINT}} opens a small floating pane at the bottom of the
-- window that listens to the microphone, with a level meter and the mode.
-- Press {{KEY_HINT}} again, Return, or click Insert, and it transcribes,
-- cleans up the text for the mode, and types it into the pane you were in.
-- Every action is also in the command palette under "Dictation", so a mouse
-- is enough.
--
-- Where the person is decides how it listens:
--
--   * Rex for Mac and Rex for Windows run these actions on their own
--     machine, where the microphone is. In a session on that machine the
--     floating pane records. In a session on another server, a pane would
--     run over there, so the recorder listens in the background here and the
--     command palette asks when to stop.
--   * Rex for iOS runs actions on the session's server, far from the phone's
--     microphone. There the palette asks for the text instead, and the
--     keyboard's microphone fills it in; the text is then cleaned up for the
--     mode here and typed into the pane, as a recording would be.

local BIN = [==[{{REX_DICTATE_BIN}}]==]
local SHELL = "com.superlogical.terminal.shell"
local KEY_HINT = "{{KEY_HINT}}"
local CATEGORY = "Dictation"

local function exec(args, opts)
  local argv = { BIN }
  for _, a in ipairs(args) do argv[#argv + 1] = a end
  local r, err = rex.exec(argv, opts or { timeout = 10 })
  if r == nil then error("rex-dictate: " .. tostring(err), 0) end
  return r
end

local function decoded(r)
  if not r.ok then
    local msg = r.stderr ~= "" and r.stderr or r.stdout
    error("rex-dictate: " .. msg:gsub("^rex%-dictate: ", ""), 0)
  end
  local v, err = rex.json.decode(r.stdout)
  if v == nil then error("rex-dictate: unexpected output: " .. tostring(err), 0) end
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

-- A floating pane running argv. Short panes sit at the bottom centre of the
-- window; tall ones in its middle.
local function float(argv, opts)
  opts = opts or {}
  local options = {
    command = argv,
    exit = { on_completion = true, quick_exit_threshold_ms = 0 },
  }
  -- The recorder starts directly, without a shell, so it listens at once.
  if opts.direct then options.shell = "none" end
  local bounds = opts.tall and { 0.12, 0.12, 0.76, 0.76 } or { 0.14, 0.73, 0.72, 0.22 }
  local _, err = rex.session.new_layer{
    bounds = bounds,
    focus = true,
    layout = { block = { flavor = SHELL, label = opts.label or "Dictation", options = options } },
  }
  if err ~= nil then error("rex-dictate: " .. tostring(err), 0) end
end

-- Runs a rex-dictate command in a tall floating pane, which stays open until
-- Return is pressed. It starts through the login shell's environment, so
-- $EDITOR and the like are set.
local function show(args, label)
  local argv = { BIN, "--pause" }
  for _, a in ipairs(args) do argv[#argv + 1] = a end
  float(argv, { tall = true, label = label })
end

-- Reload the configuration once this action has finished, so new modes get
-- their own actions.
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
      subtitle = "Choose from what the pane runs: prompt for agents, command for shells",
      detail = list.default == "auto" and "default" or nil }
  end
  for i, m in ipairs(list.modes or {}) do
    items[#items + 1] = {
      id = m.name, title = m.title, subtitle = m.description,
      icon = m.icon ~= "" and m.icon or nil,
      detail = (m.name == list.default and "default") or (i <= 9 and tostring(i)) or nil,
    }
  end
  return items
end

-- Whether the person who ran the action is at this machine, so its
-- microphone hears them. Rex for Mac and Windows run actions on their own
-- server, over a local connection; Rex for iOS runs them on the session's
-- server, over the network.
local MOBILE = { ios = true, ipados = true, android = true }
local NETWORK = { tailscale = true, tcp = true, ssh = true, websocket = true }
local function at_this_machine(ctx)
  if ctx.client_id == nil then return true end
  local list = rex.call("client.list", {})
  for _, c in ipairs((list and list.clients) or {}) do
    if c.client_id == ctx.client_id then
      local info, principal = c.info or {}, c.principal or {}
      if MOBILE[info.platform or ""] then return false end
      return not (NETWORK[principal.kind or ""] or NETWORK[principal.transport or ""])
    end
  end
  return true
end

local function title_of(mode)
  if mode == nil then return nil end
  local list = modes()
  for _, m in ipairs((list and list.modes) or {}) do
    if m.name == mode then return m.title end
  end
  return mode
end

-- Dictation with the keyboard's microphone, for people who are not at this
-- machine (Rex for iOS), or who prefer their system's dictation: the
-- palette asks for the text, which is cleaned up for the mode here and typed
-- into the pane. "<mode> mode, …" and "…, send it" work as when recording.
local function dictate_keyboard(ctx, mode, target)
  local t = title_of(mode)
  local text = rex.ui.input{
    title = t and ("Dictate: " .. t) or "Dictate",
    placeholder = "Tap the keyboard's microphone and speak, or type",
    confirm = "Clean up and insert",
    timeout = 1800,
  }
  if text == nil or text:match("^%s*$") then return end
  local args = { "clean", "--json", "--deliver", "--target", target, "--session", ctx.session_id }
  if ctx.server ~= nil then args[#args + 1] = "--server"; args[#args + 1] = ctx.server end
  if mode ~= nil then args[#args + 1] = "--mode"; args[#args + 1] = mode end
  local out = decoded(exec(args, { stdin = text, timeout = 120 }))
  if not out.ok then error("rex-dictate: " .. tostring(out.error), 0) end
end

-- Remote sessions: listen in the background, ask when to stop in the
-- palette, and type the result into the pane through Rex.
local function dictate_remote(ctx, mode, target)
  local argv = { BIN, "record", "--headless", "--no-deliver", "--result", "auto" }
  if mode ~= nil then argv[#argv + 1] = "--mode"; argv[#argv + 1] = mode end
  local h, err = rex.exec.start(argv, { detach = true })
  if h == nil then error("rex-dictate: " .. tostring(err), 0) end
  local list = modes() or { modes = {} }
  local items = {
    { id = "stop", title = "Stop and insert", icon = "plus" },
    { id = "submit", title = "Stop, insert and press Enter", icon = "terminal" },
  }
  for _, it in ipairs(mode_items(list)) do
    it.title = "Stop and insert as " .. it.title
    it.id = "mode:" .. it.id
    items[#items + 1] = it
  end
  items[#items + 1] = { id = "cancel", title = "Cancel", icon = "clock" }
  local choice = rex.ui.pick{ title = "Listening…", placeholder = "Speak, then choose", items = items, timeout = 900 }
  if choice == nil or choice == "cancel" then
    exec({ "cancel" })
    return
  end
  local stop = { "stop", "--wait" }
  if choice == "submit" then stop[#stop + 1] = "--submit" end
  if choice:sub(1, 5) == "mode:" then stop[#stop + 1] = "--mode"; stop[#stop + 1] = choice:sub(6) end
  local out = decoded(exec(stop, { timeout = 28 }))
  if not out.ok then error("rex-dictate: " .. tostring(out.error), 0) end
  local res = out.result or {}
  local parts = {}
  if res.text ~= nil and res.text ~= "" then parts[#parts + 1] = { paste = res.text } end
  if res.submit then parts[#parts + 1] = { key = "enter" } end
  if #parts == 0 then return end
  local _, cerr = rex.call("com.superlogical.terminal.input", {
    session_id = ctx.session_id, block_id = target, args = { parts = parts },
  })
  if cerr ~= nil and tostring(cerr):find("method_not_found", 1, true) then
    -- Older servers have no input method: a paste event, then Enter.
    cerr = nil
    local function event(kind, payload)
      local _, e = rex.call("block.event", {
        session_id = ctx.session_id, block_id = target, event = { type = kind, payload = payload },
      })
      cerr = cerr or e
    end
    if res.text ~= nil and res.text ~= "" then event("paste", { text = res.text }) end
    if res.submit then
      event("key", { action = "press", key = "enter" })
      event("key", { action = "release", key = "enter" })
    end
  end
  if cerr ~= nil then error("rex-dictate: " .. tostring(cerr), 0) end
end

-- Starts a dictation into the pane, in mode (nil for the default).
local function start(ctx, mode)
  local target = target_of(ctx)
  if target == nil then error("rex-dictate: no pane to type into", 0) end
  if not at_this_machine(ctx) then return dictate_keyboard(ctx, mode, target) end
  if ctx.server ~= nil then return dictate_remote(ctx, mode, target) end
  local argv = { BIN, "record", "--target", target, "--session", ctx.session_id, "--shortcut", KEY_HINT }
  if mode ~= nil then argv[#argv + 1] = "--mode"; argv[#argv + 1] = mode end
  float(argv, { direct = true })
end

-- One key starts and stops: a second press inserts the text.
local function toggle(ctx, mode, submit)
  if not at_this_machine(ctx) then return start(ctx, mode) end
  local args = { "stop" }
  if submit then args[#args + 1] = "--submit" end
  local st = decoded(exec(args))
  if st.stopped then return end
  start(ctx, mode)
end

rex.action{
  name = "dictate", title = "Dictate, or Stop and Insert", category = CATEGORY,
  description = "Listen to the microphone; run again to type the cleaned-up text into this pane.",
  keywords = "voice speech dictate microphone talk transcribe whisper",
  args = { mode = "string?" },
  run = function(ctx, args) toggle(ctx, args.mode, false) end,
}

rex.action{
  name = "dictate_submit", title = "Stop, Insert and Press Enter", category = CATEGORY,
  description = "Finish the dictation in progress and submit it. Starts one if none is running.",
  keywords = "voice speech dictate send submit run enter",
  run = function(ctx, args) toggle(ctx, nil, true) end,
}

rex.action{
  name = "dictate_keyboard", title = "Clean Up Text from the Keyboard…", category = CATEGORY,
  description = "Speak with your keyboard's microphone, or type, and get it cleaned up for the mode in this pane.",
  keywords = "voice speech dictate keyboard ios iphone ipad type text clean",
  args = { mode = "string?" },
  run = function(ctx, args)
    local target = target_of(ctx)
    if target == nil then error("rex-dictate: no pane to type into", 0) end
    dictate_keyboard(ctx, args.mode, target)
  end,
}

rex.action{
  name = "dictate_cancel", title = "Cancel Dictation", category = CATEGORY,
  keywords = "voice speech dictate stop abort",
  run = function(ctx, args) exec({ "cancel" }) end,
}

local manage_modes, redo_last

rex.action{
  name = "dictate_pick", title = "Dictate As…", category = CATEGORY,
  description = "Start a dictation in a mode, or switch the one in progress to it and insert.",
  keywords = "voice speech dictate mode command prompt email generic me",
  run = function(ctx, args)
    local list = modes()
    if list == nil then error("rex-dictate: cannot list modes; run `rex-dictate doctor`", 0) end
    if not at_this_machine(ctx) then
      local choice = rex.ui.pick{ title = "Dictate as", placeholder = "Mode", items = mode_items(list, { auto = true }) }
      if choice == nil then return end
      return start(ctx, choice ~= "auto" and choice or nil)
    end
    local st = decoded(exec({ "status", "--json" }))
    local items = mode_items(list, { auto = not st.active })
    items[#items + 1] = { id = "@manage", title = "Manage modes…", icon = "gear" }
    items[#items + 1] = { id = "@retry", title = "Redo the last recording in another mode…", icon = "clock" }
    local title = st.active and "Insert as" or "Dictate as"
    local choice = rex.ui.pick{ title = title, placeholder = "Mode", items = items }
    if choice == nil then return end
    -- Called directly: prompts do not work in an action run by rex.invoke.
    if choice == "@manage" then return manage_modes(ctx) end
    if choice == "@retry" then return redo_last(ctx) end
    if st.active then
      exec({ "stop", "--mode", choice })
    else
      start(ctx, choice)
    end
  end,
}

redo_last = function(ctx)
  if ctx.server ~= nil or not at_this_machine(ctx) then
    error("rex-dictate: redo works in sessions on the machine that recorded", 0)
  end
  local list = modes()
  if list == nil then error("rex-dictate: cannot list modes", 0) end
  local mode = rex.ui.pick{ title = "Redo the last recording as", items = mode_items(list, { auto = true }) }
  if mode == nil then return end
  local target = target_of(ctx)
  float({ BIN, "retry", "--target", target, "--session", ctx.session_id, "--mode", mode }, { direct = true })
end

rex.action{
  name = "dictate_retry", title = "Redo Last Recording As…", category = CATEGORY,
  description = "Process the last recording again in another mode, and type it into this pane.",
  keywords = "voice speech dictate again redo retry mode",
  run = function(ctx, args) redo_last(ctx) end,
}

rex.action{
  name = "dictate_default", title = "Set Default Mode…", category = CATEGORY,
  keywords = "voice speech dictate default mode",
  run = function(ctx, args)
    local list = modes()
    if list == nil then error("rex-dictate: cannot list modes", 0) end
    local mode = rex.ui.pick{ title = "Default dictation mode", items = mode_items(list, { auto = true }) }
    if mode == nil then return end
    decoded(exec({ "modes", "default", mode, "--json" }))
  end,
}

local function new_mode(ctx)
  local name = rex.ui.input{
    title = "New mode: name", placeholder = "lowercase, such as standup or slack",
    confirm = "Next",
  }
  if name == nil or name == "" then return end
  local describe = rex.ui.input{
    title = "What should " .. name .. " mode do?",
    placeholder = "Turn my rambling into a Slack message, casual, with bullet points…",
    confirm = "Write the mode",
  }
  if describe == nil then return end
  local args = { "modes", "new", name }
  if describe ~= "" then
    args[#args + 1] = "--describe"; args[#args + 1] = describe
  else
    args[#args + 1] = "--edit"
  end
  show(args, "New mode")
  reload_later()
end

manage_modes = function(ctx)
  local list = modes()
  if list == nil then error("rex-dictate: cannot list modes", 0) end
  local items = { { id = "@new", title = "New mode…", icon = "plus", subtitle = "Describe it and a model writes it, or write it yourself" } }
  for _, it in ipairs(mode_items(list)) do items[#items + 1] = it end
  local choice = rex.ui.pick{ title = "Dictation modes", items = items }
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
    show({ "modes", "edit", choice }, "Edit " .. mode.title)
  elseif what == "default" then
    decoded(exec({ "modes", "default", choice, "--json" }))
  elseif what == "copy" then
    local name = rex.ui.input{ title = "Name for the copy", placeholder = "lowercase", confirm = "Copy and edit" }
    if name == nil or name == "" then return end
    show({ "modes", "new", name, "--from", choice, "--edit" }, "New mode")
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
  name = "dictate_modes", title = "Manage Modes…", category = CATEGORY,
  description = "Create, edit, rename, delete or reset dictation modes, and set the default.",
  keywords = "voice speech dictate mode new create edit delete",
  run = function(ctx, args) manage_modes(ctx) end,
}

rex.action{
  name = "dictate_learn", title = "Learn My Writing Style…", category = CATEGORY,
  description = "Give the me mode samples of your writing; a model studies them and writes your style profile.",
  keywords = "voice speech dictate me style voice tone learn samples",
  run = function(ctx, args)
    local paths = rex.ui.input{
      title = "Writing samples",
      placeholder = "Files, folders or globs: ~/Documents/emails ~/notes/*.md",
      confirm = "Learn",
    }
    if paths == nil or paths == "" then return end
    show({ "me", "learn", paths }, "Learn my style")
  end,
}

rex.action{
  name = "dictate_history", title = "Show History", category = CATEGORY,
  keywords = "voice speech dictate history log recent",
  run = function(ctx, args) show({ "history", "-n", "25" }, "Dictation history") end,
}

rex.action{
  name = "dictate_doctor", title = "Check Setup", category = CATEGORY,
  keywords = "voice speech dictate doctor microphone setup keys providers",
  run = function(ctx, args) show({ "doctor" }, "Dictation setup") end,
}

-- One action per mode, such as "Dictate as Email", to find in the palette or
-- bind to a key: rex.bind("f6", "dictate_as_email").
do
  local list = modes()
  for _, m in ipairs((list and list.modes) or {}) do
    rex.action{
      name = "dictate_as_" .. m.name, title = "Dictate as " .. m.title, category = CATEGORY,
      description = m.description,
      keywords = "voice speech dictation mode " .. m.name,
      run = function(ctx, args) toggle(ctx, m.name, false) end,
    }
  end
end

rex.bind("{{KEY_DICTATE}}", "dictate")
rex.bind("{{KEY_PICK}}", "dictate_pick")
