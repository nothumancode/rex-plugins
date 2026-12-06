# t-rex shell hook for fish: hands t-rex the exact line you are editing, so
# it can rewrite all of it, and takes the new one back. Load it from
# ~/.config/fish/config.fish with:   t-rex hook fish | source
status is-interactive; or exit 0
set -g _t_rex_dir "$HOME/.local/state/t-rex/hook"
command mkdir -p -m 700 -- $_t_rex_dir 2>/dev/null
echo -n > $_t_rex_dir/$fish_pid.pid

function _t_rex_read
    commandline -b | string collect -N > $_t_rex_dir/$fish_pid.buffer.tmp
    and command mv -f -- $_t_rex_dir/$fish_pid.buffer.tmp $_t_rex_dir/$fish_pid.buffer
end
function _t_rex_write
    set -l f $_t_rex_dir/$fish_pid.replace
    test -r $f; or return 0
    commandline -r -- (string collect -N < $f)
    commandline -C (string length -- (commandline -b))
    command rm -f -- $f
end
function _t_rex_exit --on-event fish_exit
    command rm -f -- $_t_rex_dir/$fish_pid.* 2>/dev/null
end
for mode in default insert
    bind -M $mode \e\[7577~ _t_rex_read
    bind -M $mode \e\[7578~ _t_rex_write
end
