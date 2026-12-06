# Typing into other programs' input

What t-rex relies on to read and replace text in programs it doesn't
control. Checked in December 2026; recheck when a program changes its UI.

## Pastes and newlines

- A paste keeps its newlines as text only when the program has turned on
  **bracketed paste** (DEC mode 2004). Otherwise each newline is a carriage
  return, which runs or sends the line. sqlite3 (libedit) leaves it off:
  pasting a multi-line query there runs it. zsh, bash 5.1+, fish, Claude
  Code and Codex turn it on.
- Rex reports the mode: the terminal method `modes` lists each mode with
  `number` and `set` (2004 is `bracketed_paste`).

## Line editors

- `ctrl+a` goes to the start of the line in emacs keymaps (zsh, bash, fish,
  readline programs). In **vi mode** bash's readline inserts it as text
  (shown as `^A`); Home works there. Plain zsh binds no Home.
- PowerShell's PSReadLine uses `ctrl+a` to select all; Home goes to the start.
- With zsh-autosuggestions, End and `ctrl+e` accept the grey suggestion: to
  return to the end of the line, use right arrows.
- In bash's `bind -x` widgets, `READLINE_POINT` counts **bytes**, while
  `${#var}` counts characters in a UTF-8 locale.

## Agent input boxes, as drawn on screen

- **Claude Code**: a full-width rule, `❯` followed by a **no-break space**
  (U+00A0), the text, continuation lines indented two spaces, another rule.
  Long pastes show as `[Pasted text #N +M lines]`, so the screen does not
  hold the text. Older versions drew a box with `│` sides.
- **Codex**: `› ` and the text, continuation lines indented two spaces, then
  a blank line and the status lines.
- Both leave the terminal cursor where their own cursor is, so the screen
  and the cursor position are enough to read the input.

## Rex

- The terminal's `input` method (keys and pastes in one write) needs API
  revision 35. Against an older server, a newer `rex` CLI refuses it with
  "needs API revision 35"; an older CLI passes it on and the server answers
  `method_not_found`. An empty `parts` list makes a cheap probe: servers with
  the method refuse it as empty.
- Older servers' `block.event` key events take only some key names (`home`
  and `enter` work; `ctrl+a` and `right` did nothing), and their `format`
  areas don't match the cursor rows that `extra_cursor` reports.
- OSC 52 from any pane reaches the Rex client's clipboard: it can't carry
  data from a pane back to a program without overwriting the user's
  clipboard.
