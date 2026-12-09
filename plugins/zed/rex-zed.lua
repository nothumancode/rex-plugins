-- Load from init.lua. On a Windows host set REX_ZED_WSL_DISTRO or the
-- rex_zed_wsl_distro Lua global if Nix runs in a differently named distro.
local wsl_launch = [=[
case "$1" in
  [a-zA-Z]:[\\/]*|\\\\*) target=$(/bin/wslpath -u "$1") || exit 1 ;;
  *) target=$1 ;;
esac
if [ -n "$2" ] && [ -n "$3" ]; then
  exec rex-zed --client-cell "$2" "$3" -- "$target"
fi
exec rex-zed --cell-mouse -- "$target"
]=]
local function reported_path(anchor)
  local info = rex.block.call("com.superlogical.terminal", "pwd", { block_id = anchor })
  local path = info and info.pwd
  if not path then return nil end
  local encoded = path:match("^file://[^/]*(/.*)$")
  if encoded then
    path = encoded:gsub("%%(%x%x)", function(hex) return string.char(tonumber(hex, 16)) end)
    path = path:gsub("^/(%a:/)", "%1")
  end
  if path:match("^/") or path:match("^%a:[/\\]") then return path end
end

local distro = rex_zed_wsl_distro or os.getenv("REX_ZED_WSL_DISTRO") or "NixOS"

rex.action{
  name = "zed_open",
  title = "Zed: Open Editor",
  description = "Edit the current directory, or a supplied path, in a new Zed tab.",
  category = "Zed",
  keywords = "zed editor code project file",
  args = { path = "string?" },
  run = function(ctx, args)
    local anchor = ctx.block_id
    if not anchor then
      local view = rex.session.view{}
      for _, window in ipairs(view and view.windows or {}) do
        if window.window_id == view.active_window_id then anchor = window.focused_block_id end
      end
    end
    local process = anchor and rex.block.call("com.superlogical.terminal", "process", { block_id = anchor })
    local cwd = process and ((process.foreground or {}).cwd or (process.child or {}).cwd)
    local home = process and process.home or ""
    -- Detect the session host, even when the palette runs on another OS.
    local windows = (cwd or home):match("^%a:[/\\]") or (cwd or home):match("^\\\\")
    local command = { "rex-zed", "--", args.path or "." }
    local shell
    if windows then
      shell = "none"
      -- wsl.exe itself reports a Windows cwd. A nested shell can report
      -- its current Linux directory via OSC 7.
      local cd = cwd
      local child = process.foreground or process.child or {}
      if child.name and child.name:lower() == "wsl.exe" then cd = reported_path(anchor) or cd end
      -- --cd lets WSL translate a native Windows directory to its Linux mount.
      command = { "wsl.exe", "--distribution", distro, "--cd", cd or "~",
        "--exec", "/bin/sh", "-lc", wsl_launch, "rex-zed", args.path or "." }
      -- A new tab can still have Rex's detached 8x16 geometry at process
      -- startup. The visible source pane already has the client's font metrics.
      local size = rex.block.call("com.superlogical.terminal", "size", { block_id = anchor })
      if size and size.owner and (size.cell_width_px or 0) > 0 and (size.cell_height_px or 0) > 0 then
        table.insert(command, tostring(size.cell_width_px))
        table.insert(command, tostring(size.cell_height_px))
      end
    end
    local result, err = rex.session.new_window{
      window_label = "Zed",
      layout = rex.layout.block{
        flavor = "com.superlogical.terminal.shell", label = "Zed",
        options = { cwd = cwd, command = command, shell = shell },
      },
    }
    if not result then error("rex-zed: " .. tostring(err), 0) end
    if ctx.client_id and (ctx.origin == "key" or ctx.origin == "palette") then
      local view = rex.session.view{}
      for index, window in ipairs(view and view.windows or {}) do
        if window.window_id == result.window_id then
          rex.client.perform{ action = "client.tab.goto", args = { index = index } }
          break
        end
      end
    end
    return result
  end,
}
