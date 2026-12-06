-- doppler.lua: Doppler secrets in Rex, over Doppler's REST API (rex-doppler).
--
-- Install it, here or on another Rex host, with install.sh beside it:
--   curl -fsSL https://raw.githubusercontent.com/nothumancode/rex-plugins/main/plugins/doppler/install.sh | sh
--   curl -fsSL …/install.sh | sh -s -- HOST [--token]     HOST: a label in `rex hosts`
-- Rex for Mac and Windows run these actions from their own host's copy, even in
-- a session on another host; Rex for iOS runs them on the session's host, so
-- install it on each host you use from an iPhone.
--
-- Loaded from init.lua, it adds these actions under "Doppler" in the command
-- palette (Rex for Mac, Windows and iPhone). Each also runs as
-- `rex do NAME key=value`, and asks nothing when its arguments are given.
--
--   Doppler: Secrets…          doppler_secrets
--       Browse the secret names; pick one to set it in this pane, a new pane
--       or a new tab. From the CLI it returns the names, never values.
--   Doppler: Inject Secrets…   doppler_inject
--       Tick several secrets, or all, and set them.
--         rex do doppler_inject names=OPENAI_API_KEY,EXA_API_KEY target=split
--       names: comma-separated, or * for all. target: pane (default), split
--       or tab. block=BLOCK_ID picks the pane instead of the focused one.
--   Doppler: Switch Project and Config…   doppler_use
--       Pick the project, then the config, that the secrets actions read on
--       this Rex host. Kept in rex-doppler/use.json under the state directory.
--         rex do doppler_use project=vault config=prd
--         rex do doppler_use              (says which is in use)
--         rex do doppler_use reset=true   (back to default / dev)
--   Doppler: Set Token…        doppler_token_set
--   Doppler: Token Status      doppler_token_status
--   Doppler: Forget Token      doppler_token_forget
--
-- Secrets actions also take project= and config= for one call; otherwise they
-- read the switched-to project and config, or default / dev.
-- As a script, `rex do ./doppler.lua [project=] [config=]` returns the names.
--
-- The token. Actions run in a Rex server, which doesn't get your shell's
-- environment: Rex for Mac and Windows use the app's own server, even for a
-- session on another host; Rex for iOS uses the session's server. Doppler:
-- Set Token… checks a token with Doppler and keeps it on that host, in the
-- first of these that works:
--   macOS    the login Keychain (security)
--   Windows  a file encrypted with DPAPI for your user (PowerShell)
--   Linux    the Secret Service (secret-tool), when a keyring is running
--   else     a file encrypted with AES-256 by openssl under a random key kept
--            in a second file, both readable only by you, in rex-doppler/
--            under the state directory. This keeps the token out of plain text
--            (backups, sync, searches) but not from programs running as you.
-- DOPPLER_TOKEN in the environment, when set, wins over the stored token.
-- To store the token your shell has, run this in a shell on the host:
--   rex do ~/.config/rex/doppler.lua --action doppler_token_set from_env=true
-- To store one on a host from elsewhere, send it on stdin:
--   printf '{"token":"%s"}' "$TOKEN" | rex -S HOST do doppler_token_set --args -
-- The token never goes into a process's arguments: curl, security,
-- secret-tool, openssl and PowerShell read it on stdin.
--
-- How a value reaches a shell without being shown: the action pastes a short
-- receiver command at the shell prompt (it holds no values), which turns the
-- terminal's echo off and reads lines until a "." line. Rex then types the
-- secrets as base64 of `export NAME='value'` lines, and only once that same
-- shell is reading with echo off. The shell decodes and evals them, restores
-- the terminal, and prints the names it set. No value goes to the screen, the
-- scrollback, the shell's history, Rex's saved layout or a process's
-- arguments. Shells: zsh and bash, at their prompt.

local TERMINAL = "com.superlogical.terminal"
local SHELL_FLAVOR = "com.superlogical.terminal.shell"
local CATEGORY = "Doppler"
local DEFAULT_PROJECT, DEFAULT_CONFIG = "default", "dev"
local SHELLS = { zsh = true, bash = true }
local CHUNK = 512 -- base64 characters per typed line; macOS caps a line at 1024
local STORE_SERVICE, STORE_ACCOUNT = "rex-doppler", "token"

-- Pasted at the prompt. Holds no values: it reads them with echo off, and
-- turns xtrace off meanwhile so `set -x` can't print them.
local RECEIVER = " __dp_x=; case $- in *x*) __dp_x=1; set +x;; esac; __dp_s=$(stty -g); stty -echo; __dp=; "
	.. 'while IFS= read -r __dp_l && [ "$__dp_l" != . ]; do __dp=$__dp$__dp_l; done; '
	.. 'stty "$__dp_s"; eval "$(printf %s "$__dp" | base64 -d)"; '
	.. 'if [ -n "$__dp_x" ]; then set -x; fi; unset __dp __dp_s __dp_l __dp_x'

local function fail(msg)
	error("Doppler: " .. msg, 0)
end

local function trim(s)
	return (tostring(s or ""):gsub("^%s+", ""):gsub("%s+$", ""))
end

local function interactive(ctx)
	return ctx.origin == "palette" or ctx.origin == "key"
end

-- Shows a short result in the palette, when the action was run from it.
local function tell(ctx, title, rows)
	if not interactive(ctx) then return end
	local items = {}
	for i, row in ipairs(rows) do
		items[i] = { id = tostring(i), title = row[1], subtitle = row[2], icon = row[3] }
	end
	rex.ui.pick{ title = title, items = items, confirm = "OK" }
end

-- Host ------------------------------------------------------------------------

local host_kind
local function host()
	if host_kind == nil then
		local sep = (package and package.config or "/"):sub(1, 1)
		if os.getenv("OS") == "Windows_NT" or sep == "\\" then
			host_kind = "windows"
		else
			local r = rex.exec({ "uname", "-s" }, { timeout = 5 })
			host_kind = (r and r.ok and trim(r.stdout) == "Darwin") and "macos" or "unix"
		end
	end
	return host_kind
end

local function home()
	return os.getenv("HOME") or os.getenv("USERPROFILE") or fail("no home directory")
end

local function state_dir()
	local h = host()
	if h == "windows" then
		return (os.getenv("LOCALAPPDATA") or (home() .. "\\AppData\\Local")) .. "\\rex-doppler"
	elseif h == "macos" then
		return home() .. "/Library/Application Support/rex-doppler"
	end
	local xdg = os.getenv("XDG_STATE_HOME")
	return ((xdg and xdg ~= "") and xdg or (home() .. "/.local/state")) .. "/rex-doppler"
end

-- Token stores ----------------------------------------------------------------
-- Each store: usable() says whether it works on this host now; read() returns
-- the token or nil; write(token) returns nil or an error; erase() removes it.

local function exec_ok(argv, opts)
	local r = rex.exec(argv, opts or { timeout = 10 })
	return r ~= nil and r.ok, r
end

local function write_result(r, err)
	if r == nil then return tostring(err) end
	if not r.ok then return trim(r.stderr) ~= "" and trim(r.stderr) or ("exit " .. tostring(r.code)) end
	return nil
end

local STORES = {}

STORES.keychain = {
	label = "macOS Keychain",
	needs = "the security tool",
	usable = function()
		return host() == "macos"
	end,
	read = function()
		local ok, r = exec_ok({ "security", "find-generic-password", "-s", STORE_SERVICE, "-a", STORE_ACCOUNT, "-w" })
		if ok then return trim(r.stdout) end
	end,
	write = function(token)
		-- `security -i` reads the command on stdin, so the token isn't in argv.
		return write_result(rex.exec({ "security", "-i" }, {
			stdin = "add-generic-password -U -s " .. STORE_SERVICE .. " -a " .. STORE_ACCOUNT
				.. " -l " .. STORE_SERVICE .. " -w " .. token .. "\n",
			timeout = 10,
		}))
	end,
	erase = function()
		exec_ok({ "security", "delete-generic-password", "-s", STORE_SERVICE, "-a", STORE_ACCOUNT })
	end,
}

STORES.secret_service = {
	label = "Secret Service",
	needs = "secret-tool and a running keyring",
	usable = function()
		if host() ~= "unix" then return false end
		-- Without a running keyring (no D-Bus, a sandbox), lookup complains on stderr.
		local r = rex.exec({ "secret-tool", "lookup", "service", STORE_SERVICE, "account", "probe" }, { timeout = 10 })
		return r ~= nil and trim(r.stderr) == "" and (r.ok or r.code == 1)
	end,
	read = function()
		local ok, r = exec_ok({ "secret-tool", "lookup", "service", STORE_SERVICE, "account", STORE_ACCOUNT })
		if ok then return trim(r.stdout) end
	end,
	write = function(token)
		return write_result(rex.exec({
			"secret-tool", "store", "--label=Rex Doppler token", "service", STORE_SERVICE, "account", STORE_ACCOUNT,
		}, { stdin = token, timeout = 15 }))
	end,
	erase = function()
		exec_ok({ "secret-tool", "clear", "service", STORE_SERVICE, "account", STORE_ACCOUNT })
	end,
}

local PS_SAVE = "$t=[Console]::In.ReadToEnd().Trim(); $f=$env:REX_DOPPLER_FILE; "
	.. "New-Item -ItemType Directory -Force -Path (Split-Path $f) | Out-Null; "
	.. "ConvertTo-SecureString -String $t -AsPlainText -Force | ConvertFrom-SecureString | "
	.. "Set-Content -NoNewline -Path $f"
local PS_LOAD = "$f=$env:REX_DOPPLER_FILE; if (-not (Test-Path $f)) { exit 3 }; "
	.. "$s=(Get-Content -Raw -Path $f).Trim() | ConvertTo-SecureString; "
	.. "$b=[Runtime.InteropServices.Marshal]::SecureStringToBSTR($s); "
	.. "try { [Console]::Out.Write([Runtime.InteropServices.Marshal]::PtrToStringBSTR($b)) } "
	.. "finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($b) }"

local function powershell(script, opts)
	opts = opts or {}
	opts.env = { REX_DOPPLER_FILE = state_dir() .. "\\token.dpapi" }
	opts.timeout = opts.timeout or 20
	return rex.exec({ "powershell", "-NoProfile", "-NonInteractive", "-Command", script }, opts)
end

STORES.dpapi = {
	label = "Windows DPAPI file",
	needs = "PowerShell",
	usable = function()
		return host() == "windows"
	end,
	read = function()
		local r = powershell(PS_LOAD)
		if r and r.ok then return trim(r.stdout) end
	end,
	write = function(token)
		return write_result(powershell(PS_SAVE, { stdin = token }))
	end,
	erase = function()
		os.remove(state_dir() .. "\\token.dpapi")
	end,
}

local OPENSSL_SAVE = 'umask 077 && mkdir -p "$1" && { [ -s "$1/key" ] || openssl rand -hex 32 > "$1/key"; } '
	.. '&& openssl enc -aes-256-cbc -pbkdf2 -salt -a -pass "file:$1/key" -out "$1/token.enc"'
local OPENSSL_LOAD = '[ -s "$1/token.enc" ] || exit 3; '
	.. 'openssl enc -d -aes-256-cbc -pbkdf2 -a -pass "file:$1/key" -in "$1/token.enc"'

STORES.file = {
	label = "openssl-encrypted file",
	needs = "openssl",
	usable = function()
		return host() ~= "windows" and exec_ok({ "openssl", "version" }, { timeout = 5 })
	end,
	read = function()
		local ok, r = exec_ok({ "sh", "-c", OPENSSL_LOAD, "sh", state_dir() })
		if ok then return trim(r.stdout) end
	end,
	write = function(token)
		return write_result(rex.exec({ "sh", "-c", OPENSSL_SAVE, "sh", state_dir() }, { stdin = token, timeout = 15 }))
	end,
	erase = function()
		exec_ok({ "sh", "-c", 'rm -f "$1/token.enc" "$1/key"; rmdir "$1" 2>/dev/null; true', "sh", state_dir() })
	end,
}

local ORDER = {
	macos = { "keychain", "file" },
	windows = { "dpapi" },
	unix = { "secret_service", "file" },
}

local function stored_token()
	for _, id in ipairs(ORDER[host()]) do
		local store = STORES[id]
		if store.usable() then
			local t = store.read()
			if t ~= nil and t ~= "" then return t, store.label end
		end
	end
	return nil
end

-- Writes the token to the first store that works (or to `only`), reads it back,
-- and removes any copy in the other stores. Returns the store's label.
local function save_token(token, only)
	local ids = ORDER[host()]
	if only ~= nil then
		if STORES[only] == nil then fail("unknown store " .. only .. " (keychain, secret-service, dpapi or file)") end
		ids = { only }
	end
	local problems = {}
	for _, id in ipairs(ids) do
		local store = STORES[id]
		if store.usable() then
			local err = store.write(token)
			if err == nil and store.read() == token then
				for _, other in ipairs(ORDER[host()]) do
					if other ~= id and STORES[other].usable() then STORES[other].erase() end
				end
				return store.label
			end
			store.erase()
			problems[#problems + 1] = store.label .. ": " .. (err or "read back a different value")
		else
			problems[#problems + 1] = store.label .. " needs " .. store.needs
		end
	end
	fail("could not store the token here: " .. table.concat(problems, "; ")
		.. ". Install one of those, or set DOPPLER_TOKEN in the Rex server's environment.")
end

local function valid_token(t)
	return type(t) == "string" and #t <= 256 and t:match("^dp%.%l+%.[%w%.]+$") ~= nil
end

local function token()
	local t = os.getenv("DOPPLER_TOKEN")
	if t ~= nil and t ~= "" then return t, "DOPPLER_TOKEN" end
	local stored, label = stored_token()
	if stored ~= nil then return stored, label end
	fail("no Doppler token on this Rex host. Run Doppler: Set Token… from the palette, or in a shell here: "
		.. "rex do ~/.config/rex/doppler.lua --action doppler_token_set from_env=true")
end

-- Doppler API -----------------------------------------------------------------

local function urlencode(s)
	return (tostring(s):gsub("[^%w%-%._~]", function(c)
		return string.format("%%%02X", string.byte(c))
	end))
end

-- GET a Doppler API path. The token goes to curl on stdin, never in argv.
local function get(path, query, tok)
	local parts = {}
	for _, kv in ipairs(query) do
		parts[#parts + 1] = kv[1] .. "=" .. urlencode(kv[2])
	end
	local r, err = rex.exec({
		"curl", "--silent", "--show-error", "--fail-with-body",
		"--header", "accept: application/json",
		"--header", "@-",
		"https://api.doppler.com" .. path .. (#parts > 0 and ("?" .. table.concat(parts, "&")) or ""),
	}, { stdin = "authorization: Bearer " .. (tok or token()) .. "\n", timeout = 15 })
	if r == nil then
		fail("could not run curl: " .. tostring(err))
	end
	local ok, body = pcall(rex.json.decode, r.stdout)
	if not ok then body = nil end
	if not r.ok or type(body) ~= "table" then
		local msg = (type(body) == "table" and type(body.messages) == "table")
				and table.concat(body.messages, "; ")
			or (r.stderr ~= "" and trim(r.stderr) or "unexpected response")
		fail(msg)
	end
	return body
end

-- Every page of a Doppler list (projects, configs).
local function list_all(path, key, query)
	local out = {}
	for page = 1, 50 do
		local q = { { "page", tostring(page) }, { "per_page", "100" } }
		for _, kv in ipairs(query or {}) do q[#q + 1] = kv end
		local items = get(path, q)[key]
		if type(items) ~= "table" then fail("unexpected response listing " .. key) end
		for _, x in ipairs(items) do out[#out + 1] = x end
		if #items < 100 then break end
	end
	return out
end

-- Project and config ----------------------------------------------------------
-- Doppler: Switch Project and Config… keeps the choice on this Rex host, in
-- rex-doppler/use.json under the state directory. Names only, not a secret.

local function use_file()
	return state_dir() .. (host() == "windows" and "\\" or "/") .. "use.json"
end

local function saved_use()
	local f = io.open(use_file(), "rb")
	if f == nil then return nil end
	local text = f:read("*a")
	f:close()
	local ok, t = pcall(rex.json.decode, text or "")
	if ok and type(t) == "table" and type(t.project) == "string" and type(t.config) == "string" then
		return t
	end
end

local function save_use(project, config)
	local dir = state_dir()
	local r, err
	if host() == "windows" then
		r, err = rex.exec({ "powershell", "-NoProfile", "-NonInteractive", "-Command",
			"New-Item -ItemType Directory -Force -Path $env:REX_DOPPLER_DIR | Out-Null" },
			{ env = { REX_DOPPLER_DIR = dir }, timeout = 20 })
	else
		r, err = rex.exec({ "sh", "-c", 'umask 077 && mkdir -p "$1"', "sh", dir }, { timeout = 10 })
	end
	local problem = write_result(r, err)
	if problem then fail("could not create " .. dir .. ": " .. problem) end
	local f, ferr = io.open(use_file(), "wb")
	if f == nil then fail("could not save the choice: " .. tostring(ferr)) end
	f:write(rex.json.encode({ project = project, config = config }))
	f:close()
end

-- The project and config for a call: its arguments, else the saved choice,
-- else default / dev. A project argument other than the saved one doesn't
-- take the saved config, which may exist only in the saved project.
local function where(args)
	args = args or {}
	local saved = saved_use() or { project = DEFAULT_PROJECT, config = DEFAULT_CONFIG }
	local project = (args.project ~= nil and args.project ~= "") and args.project or saved.project
	local config = (args.config ~= nil and args.config ~= "") and args.config
		or (project == saved.project and saved.config or DEFAULT_CONFIG)
	return project, config
end

local function secret_names(project, config)
	local body = get("/v3/configs/config/secrets/names", {
		{ "project", project }, { "config", config },
		{ "include_dynamic_secrets", "false" }, { "include_managed_secrets", "true" },
	})
	if type(body.names) ~= "table" then fail("unexpected response listing names") end
	local names = {}
	for _, n in ipairs(body.names) do names[#names + 1] = n end
	table.sort(names)
	return names
end

-- Values for names (nil = all). Used only to type them into a shell; never
-- returned from an action.
local function secret_values(project, config, names)
	local query = { { "project", project }, { "config", config }, { "format", "json" } }
	if names ~= nil then query[#query + 1] = { "secrets", table.concat(names, ",") } end
	local values = get("/v3/configs/config/secrets/download", query)
	if names ~= nil then
		for _, n in ipairs(names) do
			if type(values[n]) ~= "string" then fail(n .. " is not in " .. project .. " / " .. config) end
		end
	end
	return values
end

-- Payload ---------------------------------------------------------------------

local B64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
local function base64(s)
	local out = {}
	for i = 1, #s, 3 do
		local a, b, c = s:byte(i, i + 2)
		local n = a * 65536 + (b or 0) * 256 + (c or 0)
		local i1 = math.floor(n / 262144) % 64 + 1
		local i2 = math.floor(n / 4096) % 64 + 1
		local i3 = math.floor(n / 64) % 64 + 1
		local i4 = n % 64 + 1
		out[#out + 1] = B64:sub(i1, i1) .. B64:sub(i2, i2)
			.. (b and B64:sub(i3, i3) or "=") .. (c and B64:sub(i4, i4) or "=")
	end
	return table.concat(out)
end

local function sh_quote(s)
	return "'" .. s:gsub("'", "'\\''") .. "'"
end

-- The script the shell evals, as typed lines: base64 in CHUNK pieces, then ".".
local function payload(values, names, project, config)
	local lines = {}
	for _, n in ipairs(names) do
		if not n:match("^[%a_][%w_]*$") then fail(n .. " is not a valid variable name") end
		if values[n]:find("\0", 1, true) then fail(n .. " contains a NUL byte") end
		lines[#lines + 1] = "export " .. n .. "=" .. sh_quote(values[n])
	end
	local note = string.format("doppler: set %d from %s / %s: %s", #names, project, config, table.concat(names, " "))
	lines[#lines + 1] = "printf '\\033[2m%s\\033[0m\\n' " .. sh_quote(note)
	local encoded = base64(table.concat(lines, "\n") .. "\n")
	local typed = {}
	for i = 1, #encoded, CHUNK do
		typed[#typed + 1] = encoded:sub(i, i + CHUNK - 1) .. "\r"
	end
	typed[#typed + 1] = ".\r"
	return typed
end

-- Panes -----------------------------------------------------------------------

local function nap(seconds)
	if rex.sleep then rex.sleep(seconds) else rex.exec({ "sleep", tostring(seconds) }) end
end

local function term(block_id, method, params)
	params = params or {}
	params.block_id = block_id
	return rex.block.call(TERMINAL, method, params)
end

-- The pane's foreground process and input mode, or nil if it can't be read.
local function pane_state(block_id)
	local ok1, p = pcall(term, block_id, "process")
	local ok2, m = pcall(term, block_id, "input_mode")
	if not ok1 or not ok2 or type(p) ~= "table" or type(m) ~= "table" then return nil end
	return p.foreground or {}, m
end

-- A zsh or bash waiting at its prompt: its line editor has the terminal raw.
local function at_prompt(fg, mode)
	return fg ~= nil and SHELLS[fg.name or ""] == true and mode.canonical == false and mode.echo == false
end

local function wait_for(seconds, check)
	for _ = 1, math.floor(seconds / 0.05) do
		if check() then return true end
		nap(0.05)
	end
	return check()
end

local function focused_block(ctx)
	if ctx.block_id ~= nil then return ctx.block_id end
	local view = rex.session.view{}
	for _, w in ipairs((view and view.windows) or {}) do
		if w.window_id == view.active_window_id then return w.focused_block_id end
	end
	return nil
end

local function new_pane(ctx, target, project, config)
	local layout = { block = { flavor = SHELL_FLAVOR, label = "doppler" } }
	local r, err
	if target == "tab" then
		r, err = rex.session.new_window{ layout = layout, focus = true, window_label = project .. " / " .. config }
	else
		r, err = rex.session.new_split{
			anchor_id = focused_block(ctx), direction = "horizontal", side = "after", focus = true, layout = layout,
		}
	end
	if r == nil or type(r.block_ids) ~= "table" or r.block_ids[1] == nil then
		fail("could not open a new " .. (target == "tab" and "tab" or "pane") .. ": " .. tostring(err))
	end
	return r.block_ids[1]
end

-- Sets the secrets in the shell at block_id's prompt.
local function inject(ctx, block_id, values, names, project, config, wait_seconds)
	local fg, mode
	local ready = wait_for(wait_seconds, function()
		fg, mode = pane_state(block_id)
		return at_prompt(fg, mode)
	end)
	if not ready then
		local what = fg and fg.name and ("it is running " .. fg.name) or "its state can't be read"
		fail("the pane isn't at a zsh or bash prompt (" .. what .. "). Nothing was sent.")
	end
	local shell_pid = fg.pid

	-- Clear what's typed at the prompt (^E ^U), then paste the receiver so
	-- line-editor plugins can't change it.
	term(block_id, "write", { data = "\5\21" })
	local ok, err = rex.call("block.event", {
		session_id = ctx.session_id or rex.session_id, block_id = block_id,
		event = { type = "paste", payload = { text = RECEIVER } },
	})
	if ok == nil and err ~= nil then fail("could not paste into the pane: " .. tostring(err)) end
	nap(0.05)
	term(block_id, "write", { data = "\r" })

	-- Send values only to that same shell, reading with echo off.
	local receiving = wait_for(5, function()
		local f, m = pane_state(block_id)
		return f ~= nil and f.pid == shell_pid and m.canonical == true and m.echo == false
	end)
	if not receiving then
		term(block_id, "write", { data = "\3" })
		fail("the shell didn't start reading with echo off. Nothing was sent.")
	end
	for _, line in ipairs(payload(values, names, project, config)) do
		term(block_id, "write", { data = line })
	end

	local done = wait_for(5, function()
		local f, m = pane_state(block_id)
		return f ~= nil and f.pid == shell_pid and at_prompt(f, m)
	end)
	if not done then fail("sent, but the shell hasn't returned to its prompt") end
end

-- Prompts ---------------------------------------------------------------------

local function split_names(s)
	local names = {}
	for n in tostring(s):gmatch("[^,%s]+") do names[#names + 1] = n end
	return names
end

local function name_items(names)
	local items = {}
	for _, n in ipairs(names) do items[#items + 1] = { id = n, title = n, icon = "tag" } end
	return items
end

-- Returns a list of names, or "*" for all, or nil if cancelled.
local function pick_names(project, config)
	local all = secret_names(project, config)
	local items = name_items(all)
	table.insert(items, 1, { id = "*", title = "All " .. #all .. " secrets", icon = "star" })
	local chosen = rex.ui.pick{
		title = "Inject from " .. project .. " / " .. config,
		placeholder = "Filter secrets, tick the ones to set",
		items = items, multiple = true, confirm = "Next",
	}
	if chosen == nil or #chosen == 0 then return nil end
	for _, id in ipairs(chosen) do
		if id == "*" then return "*" end
	end
	return chosen
end

-- "pane", "split" or "tab", or nil if cancelled. Lists "This pane" last, and
-- says why, when the focused pane isn't a shell at its prompt.
local function pick_target(ctx, what)
	local here = focused_block(ctx)
	local fg, mode
	if here ~= nil then fg, mode = pane_state(here) end
	local ready = mode ~= nil and at_prompt(fg, mode)
	local this = {
		id = "pane", title = "This pane", icon = "terminal",
		subtitle = ready and (fg.name .. " at its prompt")
			or ("not now: " .. ((fg and fg.name) and ("it is running " .. fg.name) or "no shell here")),
	}
	local items = {
		{ id = "split", title = "New pane", subtitle = "split beside this one", icon = "plus" },
		{ id = "tab", title = "New tab", icon = "plus" },
	}
	table.insert(items, ready and 1 or 3, this)
	return rex.ui.pick{ title = "Set " .. what .. " in", items = items, confirm = "Set" }
end

-- Actions ---------------------------------------------------------------------

local function run_inject(ctx, args)
	local project, config = where(args)
	local names, all, target = nil, false, args.target

	if args.names ~= nil and args.names ~= "" then
		if args.names == "*" or args.names == "all" then all = true else names = split_names(args.names) end
	elseif interactive(ctx) then
		local chosen = pick_names(project, config)
		if chosen == nil then return nil end
		if chosen == "*" then all = true else names = chosen end
	else
		fail("names is required, e.g. names=OPENAI_API_KEY,EXA_API_KEY or names='*'")
	end

	if target == nil and interactive(ctx) and args.block == nil then
		target = pick_target(ctx, all and "all secrets" or (#names == 1 and names[1] or (#names .. " secrets")))
		if target == nil then return nil end
	end
	target = target or "pane"
	if target ~= "pane" and target ~= "split" and target ~= "tab" then
		fail("target must be pane, split or tab")
	end

	-- Fetch before touching any pane, so a Doppler error changes nothing.
	local values = secret_values(project, config, (not all) and names or nil)
	if all then
		names = {}
		for n in pairs(values) do names[#names + 1] = n end
		table.sort(names)
	end
	if #names == 0 then fail("no secrets in " .. project .. " / " .. config) end

	local block_id, wait = args.block, 0
	if target == "pane" then
		block_id = block_id or focused_block(ctx)
		if block_id == nil then fail("no pane to inject into") end
	else
		block_id = new_pane(ctx, target, project, config)
		wait = 15
	end
	inject(ctx, block_id, values, names, project, config, wait)
	values = nil
	return { project = project, config = config, names = names, block_id = block_id, target = target }
end

local function run_secrets(ctx, args)
	local project, config = where(args)
	local names = secret_names(project, config)
	if not interactive(ctx) then return names end
	local name = rex.ui.pick{
		title = project .. " / " .. config .. " · " .. #names .. " secrets",
		placeholder = "Filter secrets",
		items = name_items(names), confirm = "Set in…",
	}
	if name == nil then return nil end
	local target = pick_target(ctx, name)
	if target == nil then return nil end
	return run_inject(ctx, { names = name, target = target, project = project, config = config })
end

local function pick_project(current)
	local items = {}
	for _, p in ipairs(list_all("/v3/projects", "projects")) do
		local desc = trim(p.description)
		items[#items + 1] = {
			id = p.slug, title = p.name or p.slug, icon = "folder",
			subtitle = desc ~= "" and desc or nil,
			detail = p.slug == current and "current" or nil,
		}
	end
	if #items == 0 then fail("this token sees no projects") end
	return rex.ui.pick{
		title = "Doppler project", placeholder = "Filter projects",
		items = items, confirm = "Next",
	}
end

local function pick_config(project, current)
	local items = {}
	for _, c in ipairs(list_all("/v3/configs", "configs", { { "project", project } })) do
		items[#items + 1] = {
			id = c.name, title = c.name,
			icon = c.root and "server" or "branch",
			subtitle = c.root and ("environment " .. tostring(c.environment))
				or ("branch of " .. tostring(c.environment)),
			detail = c.name == current and "current" or nil,
		}
	end
	if #items == 0 then fail("project " .. project .. " has no configs") end
	return rex.ui.pick{
		title = "Config in " .. project, placeholder = "Filter configs",
		items = items, confirm = "Use",
	}
end

local function run_use(ctx, args)
	if args.reset then
		os.remove(use_file())
		return { project = DEFAULT_PROJECT, config = DEFAULT_CONFIG, saved = false }
	end
	local cur_project, cur_config = where({})
	local project = (args.project ~= nil and args.project ~= "") and args.project or nil
	local config = (args.config ~= nil and args.config ~= "") and args.config or nil

	if project == nil and config == nil and not interactive(ctx) then
		return { project = cur_project, config = cur_config, saved = saved_use() ~= nil }
	end
	if project == nil then
		if interactive(ctx) then
			project = pick_project(cur_project)
			if project == nil then return nil end
		else
			project = cur_project
		end
	end
	if config == nil then
		if not interactive(ctx) then fail("config is required with project, e.g. project=" .. project .. " config=dev") end
		config = pick_config(project, project == cur_project and cur_config or nil)
		if config == nil then return nil end
	end

	-- Doppler says whether this token can read that config before it's saved.
	local c = get("/v3/configs/config", { { "project", project }, { "config", config } }).config
	if type(c) ~= "table" then fail("unexpected response checking " .. project .. " / " .. config) end
	save_use(project, config)
	tell(ctx, "Doppler: using " .. project .. " / " .. config, {
		{ project .. " / " .. config, "Secrets… and Inject Secrets… read from here on this Rex host", "star" },
	})
	return { project = project, config = config, environment = c.environment, saved = true }
end

local function run_token_set(ctx, args)
	local tok = args.token
	if (tok == nil or tok == "") and args.from_env then tok = os.getenv("DOPPLER_TOKEN") end
	if tok == nil or tok == "" then
		if not interactive(ctx) then
			fail("give the token on stdin with --args - and {\"token\": \"…\"}, or from_env=true")
		end
		tok = rex.ui.input{
			title = "Doppler token for this Rex host",
			placeholder = "dp.pt.… (shows while you paste it; stored encrypted)",
			confirm = "Check and save",
		}
		if tok == nil then return nil end
	end
	tok = trim(tok)
	if not valid_token(tok) then fail("that isn't a Doppler token (dp.pt.…, dp.st.…, dp.sa.…)") end
	local me = get("/v3/me", {}, tok)
	local only = args.store and (args.store:gsub("-", "_")) or nil
	local label = save_token(tok, only)
	tok = nil
	local workplace = type(me.workplace) == "table" and me.workplace.name or "?"
	tell(ctx, "Doppler token saved", {
		{ "Saved in the " .. label, (me.type or "?") .. " token " .. tostring(me.name or "") .. " for " .. workplace, "gear" },
	})
	return { stored_in = label, workplace = workplace, token_type = me.type, token_name = me.name }
end

local function run_token_status(ctx)
	local tok, source = token()
	local me = get("/v3/me", {}, tok)
	tok = nil
	local workplace = type(me.workplace) == "table" and me.workplace.name or "?"
	tell(ctx, "Doppler token", {
		{ "From " .. source, (me.type or "?") .. " token " .. tostring(me.name or "") .. " for " .. workplace, "gear" },
	})
	return { source = source, workplace = workplace, token_type = me.type, token_name = me.name, host = host() }
end

local function run_token_forget(ctx)
	if interactive(ctx) then
		local choice = rex.ui.pick{
			title = "Forget the Doppler token stored on this host?",
			items = {
				{ id = "forget", title = "Forget it", subtitle = "the Doppler actions stop working here until you set one again" },
				{ id = "keep", title = "Keep it" },
			},
		}
		if choice ~= "forget" then return nil end
	end
	local erased = {}
	for _, id in ipairs(ORDER[host()]) do
		local store = STORES[id]
		if store.usable() and store.read() ~= nil then
			store.erase()
			erased[#erased + 1] = store.label
		end
	end
	return { erased = erased, doppler_token_env_still_set = os.getenv("DOPPLER_TOKEN") ~= nil }
end

local function define_actions()
	local where_args = { project = "string?", config = "string?" }
	rex.action{
		name = "doppler_secrets",
		title = "Doppler: Secrets…",
		description = "Browse Doppler secret names and set one as an environment variable in a pane or tab. From the CLI, returns the names only.",
		category = CATEGORY,
		keywords = "doppler secret secrets names keys list browse env inject",
		args = where_args,
		run = run_secrets,
	}
	rex.action{
		name = "doppler_inject",
		title = "Doppler: Inject Secrets…",
		description = "Set several Doppler secrets as environment variables in this pane, a new pane or a new tab, without showing their values.",
		category = CATEGORY,
		keywords = "doppler secret secrets env environment variable export inject credential token key multiple",
		args = {
			names = "string?", target = "string?", block = "string?",
			project = "string?", config = "string?",
		},
		run = run_inject,
	}
	rex.action{
		name = "doppler_use",
		title = "Doppler: Switch Project and Config…",
		description = "Choose the Doppler project and config that the secrets actions read on this Rex host (default: default / dev). From the CLI without arguments, says which is in use.",
		category = CATEGORY,
		keywords = "doppler project config environment switch use select default change dev stg prd",
		args = { project = "string?", config = "string?", reset = "boolean?" },
		run = run_use,
	}
	rex.action{
		name = "doppler_token_set",
		title = "Doppler: Set Token…",
		description = "Check a Doppler token and keep it encrypted on this Rex host (Keychain, DPAPI, Secret Service or an encrypted file).",
		category = CATEGORY,
		keywords = "doppler token set store save login keychain credential",
		args = { token = "string?", from_env = "boolean?", store = "string?" },
		run = run_token_set,
	}
	rex.action{
		name = "doppler_token_status",
		title = "Doppler: Token Status",
		description = "Say where the Doppler token comes from on this host and what Doppler says it is.",
		category = CATEGORY,
		keywords = "doppler token status whoami check",
		run = run_token_status,
	}
	rex.action{
		name = "doppler_token_forget",
		title = "Doppler: Forget Token",
		description = "Remove the Doppler token stored on this Rex host.",
		category = CATEGORY,
		keywords = "doppler token forget remove delete logout",
		run = run_token_forget,
	}
end

define_actions()

-- As a script (`rex do ./doppler.lua`), return the names. With --action the
-- file runs first with the action's arguments: skip the listing then, and never
-- raise here, which would stop the action.
if rex.args ~= nil then
	for k in pairs(rex.args) do
		if k ~= "project" and k ~= "config" then return nil end
	end
	local ok, names = pcall(secret_names, where(rex.args))
	return ok and names or { error = names }
end
