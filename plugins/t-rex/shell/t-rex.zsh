# t-rex shell hook for zsh: hands t-rex the exact line you are editing, so
# it can rewrite all of it, several lines included, and takes the new one
# back. Load it from ~/.zshrc with:   eval "$(t-rex hook zsh)"
[[ -o interactive ]] || return 0
typeset -g _t_rex_dir="$HOME/.local/state/t-rex/hook"
command mkdir -p -m 700 -- "$_t_rex_dir" 2>/dev/null
: >| "$_t_rex_dir/$$.pid"

_t_rex_read() {
  print -rn -- "$BUFFER" >| "$_t_rex_dir/$$.buffer.tmp" &&
    command mv -f -- "$_t_rex_dir/$$.buffer.tmp" "$_t_rex_dir/$$.buffer"
}
_t_rex_write() {
  local f="$_t_rex_dir/$$.replace"
  [[ -r $f ]] || return 0
  local new
  new="$(<"$f"; print -n x)"
  BUFFER="${new%x}"
  CURSOR=${#BUFFER}
  command rm -f -- "$f"
  zle -R
}
_t_rex_exit() { command rm -f -- "$_t_rex_dir/$$".* 2>/dev/null }

zle -N _t_rex_read
zle -N _t_rex_write
for _t_rex_map in emacs viins vicmd; do
  bindkey -M $_t_rex_map '\e[7577~' _t_rex_read
  bindkey -M $_t_rex_map '\e[7578~' _t_rex_write
done
unset _t_rex_map
autoload -Uz add-zsh-hook && add-zsh-hook zshexit _t_rex_exit
