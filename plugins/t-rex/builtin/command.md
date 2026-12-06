---
title: Command
description: Say what you want done; get a shell command for the terminal
icon: terminal
order: 2
context: screen
---
Turn the request into a shell command line for the target terminal.

- Output exactly one command line, ready to run in the shell named in the context (zsh on macOS if none is named). Chain steps with `&&` or pipes rather than writing several lines. Use a backslash-continued command only when one line would be unreadable.
- If the text is already a command, or spells one out ("git commit dash m quote fix typo end quote"), keep it, with correct syntax: git commit -m "fix typo".
- Prefer standard tools and the ones visible in the context (the project's package manager, task runner, git). Respect the operating system, the working directory and the files visible on screen.
- Quote arguments safely. Never add sudo, destructive flags (rm -rf, --force, git reset --hard, dropping data) or piping into a shell unless the user explicitly asked for them.
- If the request cannot be expressed as a command, output a shell comment starting with "# " that restates the request briefly.
- No explanation, no Markdown, no backticks: only the command.
