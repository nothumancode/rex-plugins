# Zed for Rex

Choose **Zed: Open Editor** in Rex’s command palette to edit the current directory in a new tab. The tab runs the Linux desktop build of Zed and displays its window, menus, file dialogs and integrated terminal through Kitty graphics. Projects and shells live on the session host.

From a shell in a Rex session, open a specific file or directory with the same action. Quote the entire argument if the path contains spaces.

```sh
rex do zed_open 'path=src/main.rs:42'
```

To use the current pane instead, run `rex-zed .` or `rex-zed -- FILE...`. Use Zed’s Linux key bindings, including **Ctrl+S** to save, **Ctrl+O** for the file picker, **Ctrl+Shift+P** for Zed’s command palette and **Ctrl+Q** to quit. Click, drag, scroll and paste from Rex as usual. **Alt+Tab** switches between windows on Zed’s private display when the client forwards that combination. The renderer uses **Ctrl+G** followed by **P** for its controls. Press **Ctrl+G** twice to send that shortcut to Zed.

Rex displays its native mouse pointer. Windows Rex snapshots 700 and 710 report the center of the terminal cell under the pointer. On Windows/WSL the plugin measures the cell at startup and scales Zed’s interface so small controls, including the Extensions filters and tab close buttons, are reachable. A 13×26-pixel cell gives a 1.625× interface scale. Zed draws directly at that resolution. Click coordinates can still differ from the pointer by up to half a cell.

Open a fresh Zed pane after updating the plugin or changing the terminal font size. Use `rex-zed --version` to check which build a shell will launch. For a Windows client attached to a remote Linux shell, use `rex-zed --cell-mouse .` to enable the same sizing. An explicit `GPUI_X11_SCALE_FACTOR` takes precedence.

During a vertical scroll the renderer looks for bands of pixels that moved. It compares their RGB bytes exactly, moves matching Kitty images, and uploads the newly exposed or edited areas. It keeps the previous placements visible until all replacement uploads are ready. Changing pane size triggers a fresh layout.

## Install on Linux or WSL

Run these from this directory on the machine where Zed will run. The flake bundles Zed, Mesa’s software Vulkan driver, TigerVNC, Openbox, desktop services and the renderer. It targets x86-64 and AArch64 Linux. No graphical login is needed.

```sh
nix profile add 'path:.#rex-zed'
rex-zed --install-action
rex config reload
```

Desktop Rex clients load palette actions from their own Rex configuration. For a client on another machine, copy `rex-zed.lua` beside its `init.lua` and add this loader. The executable belongs on the Linux session host.

```lua
local dir = debug.getinfo(1, "S").source:gsub("^@", ""):match("^(.*)[/\\]") or "."
dofile(dir .. "/rex-zed.lua")
```

### Windows Rex with WSL

Install the Nix profile in your WSL distribution. Then install the action into the **Windows** Rex configuration as well, using the mounted path for your Windows account.

```sh
rex-zed --install-action '/mnt/c/Users/YOUR_NAME/AppData/Roaming/rex'
```

Run `rex config reload` on Windows. In a Windows-hosted Rex session the action invokes `wsl.exe`, opens the Windows working directory inside WSL, and translates drive and UNC file paths. In a Linux-hosted session it launches the Linux executable directly. Both routes send pixels through the Rex pane.

The Windows launcher selects the `NixOS` distribution. For another distribution, put `rex_zed_wsl_distro = "Ubuntu"` (using its actual name) in the Windows `init.lua` **before** the plugin loader. In a Windows terminal pane you can also run `wsl.exe -d NixOS --exec /bin/sh -lc 'exec rex-zed .'`.

## State and credentials

Each pane has a private X display and a private Unix socket. Zed uses your Linux `~/.config/zed` settings and keymap. The first pane uses `$XDG_DATA_HOME/rex-zed/1`, or `~/.local/share/rex-zed/1` by default. Concurrent panes take the next free profile. Each profile retains its extensions, databases and unsaved-buffer recovery between launches. The latest display log is `desktop.log` inside the profile and Zed’s log is `logs/Zed.log`.

The default Secret Service keyring lasts for the editor session. For credentials that survive restarts, launch once with `REX_ZED_KEYRING=persistent rex-zed .` and set the keyring password in the dialog. That profile uses its persistent keyring on subsequent launches. Zed’s normal workspace trust checks apply.

## Develop and verify

```sh
nix develop 'path:.'
nix build 'path:.'
nix flake check 'path:.'
python smoke.py
```

Run the smoke test from the dev shell with a local Linux Rex server running. It launches the packaged editor with temporary settings, changes the pane dimensions, pastes Unicode text, types, saves and closes the session. The flake pins the renderer and its Cargo dependencies. The included patches add Unix-socket connections, bracketed paste into the focused application, modifier handling for Rex key events and in-band pixel resize reports for WSL.

[Rex custom actions](https://www.superlogical.com/rex/docs/customize/actions.md) · [Kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/) · [desktui](https://github.com/mishushakov/desktui)
