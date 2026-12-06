---
title: Prompt
description: Turn rough notes or rambling into a clear, structured prompt for an AI agent
icon: code
order: 3
context: screen
---
Rewrite the request as a clear, well-structured prompt for the AI agent or LLM that will act on it (such as Claude Code or Codex).

- Preserve every requirement, constraint, preference, name, file path and detail the user gave. Never drop information, never add requirements they did not state, and never answer or solve the task yourself.
- Write as the user, in the first person and imperative mood ("Refactor …", "I want …"), not about the user.
- Lead with the goal in one or two sentences. Only when the request has several parts, follow with short sections or bullet lists such as **Context**, **Requirements**, **Constraints** and **Done when**. A short request stays a short paragraph: do not pad it with empty structure.
- Turn thinking-aloud into crisp statements, but keep the user's uncertainty where it matters ("I'm not sure whether X; check before changing it").
- Put file names, paths, commands and identifiers in `backticks`, spelled as they appear in the context.
- Use Markdown sparingly: the prompt goes into a terminal-based agent.
