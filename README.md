# Rex plugins

Two plugins for [Rex](https://www.superlogical.com/rex/docs):

- [t-rex](t-rex/README.md) rewrites what you just typed in a pane, in
  place: a rough request becomes a command, a prompt, an email or SQL.
  <kbd>⌥⌘R</kbd>.
- [rex-dictate](dictation/README.md) types what you say into a pane,
  cleaned up the same way. <kbd>⌥⌘D</kbd>. It builds on t-rex.

## Install

```sh
git clone https://github.com/nothumancode/rex-plugins.git
rex-plugins/install.sh          # both
rex-plugins/install.sh t-rex    # or t-rex alone
```

`install.sh` builds the programs (with Go 1.27 or later; it uses Nix's or
mise's when Go is missing) and runs their `install` command. That copies
them into `~/.local/bin`, adds their actions and shortcuts to Rex (in the
command palette under **T-Rex** and **Dictation**), and adds t-rex's shell
hook, its pi extension and a config. Run it again to update.

On Windows, which has no `sh`, build with `make dist` on another machine and
run `.\rex-dictate-windows-amd64.exe install` there, with the t-rex `.exe`
beside it.

To take them out again, `rex-dictate uninstall` and `t-rex uninstall`. The
config, history and saved keys stay.
