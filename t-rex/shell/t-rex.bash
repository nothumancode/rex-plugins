# t-rex shell hook for bash: hands t-rex the exact line you are editing, so
# it can rewrite all of it, and takes the new one back. Load it from
# ~/.bashrc with:   eval "$(t-rex hook bash)"
[[ $- == *i* ]] || return 0
_t_rex_dir="$HOME/.local/state/t-rex/hook"
command mkdir -p -m 700 -- "$_t_rex_dir" 2>/dev/null
: > "$_t_rex_dir/$$.pid"

_t_rex_read() {
  printf '%s' "$READLINE_LINE" > "$_t_rex_dir/$$.buffer.tmp" &&
    command mv -f -- "$_t_rex_dir/$$.buffer.tmp" "$_t_rex_dir/$$.buffer"
}
_t_rex_write() {
  local f="$_t_rex_dir/$$.replace"
  [[ -r $f ]] || return 0
  local new
  new="$(cat -- "$f"; printf x)"
  READLINE_LINE="${new%x}"
  # READLINE_POINT counts bytes: measure the line in the C locale.
  local LC_ALL=C
  READLINE_POINT=${#READLINE_LINE}
  command rm -f -- "$f"
}
bind -m emacs -x '"\e[7577~": _t_rex_read' 2>/dev/null
bind -m emacs -x '"\e[7578~": _t_rex_write' 2>/dev/null
bind -m vi-insert -x '"\e[7577~": _t_rex_read' 2>/dev/null
bind -m vi-insert -x '"\e[7578~": _t_rex_write' 2>/dev/null
trap 'command rm -f -- "$_t_rex_dir/$$".* 2>/dev/null' EXIT
