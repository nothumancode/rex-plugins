// t-rex for pi: rewrite what you typed in pi's editor, in place.
//
// Installed by `t-rex install`, which writes the path of the t-rex binary
// below. Installing again replaces this file: put changes of your own in
// another extension beside it.
//
// Two ways in:
//
//   * In Rex, ⌥⌘R (Ctrl+Alt+R on Windows) rewrites pi's editor as it does a
//     shell's line. This extension is t-rex's hook in pi: when t-rex writes
//     its private read sequence, the editor's text goes to a file it reads,
//     and the write sequence puts the result back. Exact text, several lines
//     included, wherever the cursor is.
//   * In pi itself, in any terminal: Ctrl+Alt+R rewrites in t-rex's default
//     mode, Ctrl+Alt+Shift+R asks for the mode first, and offers to undo
//     while the last result is still in the editor. The result shows in
//     place of the editor, scrolling when it's taller than the terminal,
//     and pi asks before replacing your text. (A slash command can't do
//     this: typing it replaces the text it would rewrite.)
//
// @ts-nocheck

import { spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { matchesKey, truncateToWidth, wrapTextWithAnsi } from "@earendil-works/pi-tui";

const BIN = String.raw`{{T_REX_BIN}}`;

// The same folder and sequences as t-rex's shell hooks.
const HOOK_DIR = process.env.T_REX_HOOK_DIR || path.join(os.homedir(), ".local", "state", "t-rex", "hook");
const READ = "\x1b[7577~";
const WRITE = "\x1b[7578~";
const hookFile = (ext: string) => path.join(HOOK_DIR, `${process.pid}.${ext}`);

type Outcome = {
  ok: boolean;
  error?: string;
  result?: string;
  mode?: string;
  title?: string;
  preview?: boolean;
};

type Mode = { name: string; title: string; description: string };

// Runs t-rex with args, text on stdin, and returns what it printed.
function trex(args: string[], input: string, cwd: string, timeoutMs = 120_000): Promise<string> {
  return new Promise((resolve, reject) => {
    const child = spawn(BIN, args, { cwd, stdio: ["pipe", "pipe", "pipe"] });
    let out = "";
    let err = "";
    const timer = setTimeout(() => child.kill(), timeoutMs);
    child.stdout.on("data", (d) => (out += d));
    child.stderr.on("data", (d) => (err += d));
    child.on("error", (e) => {
      clearTimeout(timer);
      reject(new Error(`t-rex: ${e.message} (is t-rex at ${BIN}? run \`t-rex install\` again)`));
    });
    child.on("close", () => {
      clearTimeout(timer);
      if (out.trim() === "" && err.trim() !== "") reject(new Error(err.trim()));
      else resolve(out);
    });
    child.stdin.end(input);
  });
}

const SPINNER = ["⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"];

function removeHookFiles() {
  for (const ext of ["pid", "buffer", "buffer.tmp", "replace"]) {
    try {
      fs.unlinkSync(hookFile(ext));
    } catch {}
  }
}

export default function (pi: ExtensionAPI) {
  let unsubscribe: (() => void) | undefined;
  // The last rewrite, for undo.
  let last: { before: string; after: string } | undefined;
  let modes: Mode[] | undefined;

  async function listModes(cwd: string): Promise<Mode[]> {
    if (modes) return modes;
    try {
      const list = JSON.parse(await trex(["modes", "list", "--json"], "", cwd, 10_000));
      modes = list.modes ?? [];
    } catch {
      modes = [];
    }
    return modes!;
  }

  function put(ctx, before: string, after: string) {
    last = { before, after };
    ctx.ui.setEditorText(after);
  }

  // Rewrites the editor's text in mode (undefined: t-rex's default, where
  // auto means prompt, as the text is going to pi).
  // review shows the result in place of the editor, whole: it scrolls
  // when it's taller than the terminal (pi trims widgets and dialogs to
  // fit, which hid most of a long result). Returns what to do with it.
  function review(ctx, out: Outcome): Promise<string> {
    const choices = [
      ["replace", "Replace"],
      ["edit", "Edit, then replace"],
      ["mode", "Another mode…"],
      ["keep", "Keep mine"],
    ];
    const title = out.title ?? out.mode ?? "Rewrite";
    return ctx.ui.custom(
      (tui, theme, _keys, done) => {
        let top = 0;
        let sel = 0;
        let cache: { width: number; rows: string[] } | undefined;
        const body = (width: number) => {
          if (!cache || cache.width !== width) {
            cache = { width, rows: wrapTextWithAnsi(out.result, Math.max(10, width - 2)).map((r) => " " + r) };
          }
          return cache.rows;
        };
        // Room for the text: the terminal less the heading, the choices,
        // the hint and pi's footer.
        const room = () => Math.max(3, (process.stdout.rows || 24) - 9);
        let shown = 0;
        let total = 0;
        return {
          render(width: number): string[] {
            const rows = body(width);
            total = rows.length;
            shown = Math.min(room(), total);
            top = Math.max(0, Math.min(top, total - shown));
            const where = total > shown ? `  lines ${top + 1}–${top + shown} of ${total}` : "";
            const pick = choices
              .map(([, label], i) => (i === sel ? theme.fg("accent", `→ ${label}`) : `  ${label}`))
              .join("  ");
            const hint = ["←→ choose", "enter confirms", "esc keeps yours", ...(total > shown ? ["↑↓ scroll", "space/b page"] : [])];
            return [
              theme.fg("accent", ` T-Rex · ${title} — replaces your text`) + theme.fg("dim", where),
              "",
              ...rows.slice(top, top + shown),
              theme.fg("dim", "─".repeat(width)),
              " " + pick,
              theme.fg("dim", " " + hint.join(" · ")),
            ].map((l) => truncateToWidth(l, width));
          },
          handleInput(data: string): void {
            const page = Math.max(1, shown - 1);
            if (matchesKey(data, "enter")) return done(choices[sel][0]);
            if (matchesKey(data, "escape") || matchesKey(data, "ctrl+c")) return done("keep");
            if (matchesKey(data, "left") || matchesKey(data, "shift+tab")) sel = (sel + choices.length - 1) % choices.length;
            else if (matchesKey(data, "right") || matchesKey(data, "tab")) sel = (sel + 1) % choices.length;
            else if (matchesKey(data, "up") || data === "k") top -= 1;
            else if (matchesKey(data, "down") || data === "j") top += 1;
            // pi keeps Page Up and Page Down for its transcript, so they
            // may not arrive here: space and b page, as in less.
            else if (matchesKey(data, "pageUp") || data === "b") top -= page;
            else if (matchesKey(data, "pageDown") || data === " ") top += page;
            else if (matchesKey(data, "home")) top = 0;
            else if (matchesKey(data, "end")) top = total;
            else if (data === "r") return done("replace");
            else if (data === "e") return done("edit");
            else if (data === "m") return done("mode");
            else return;
            tui.requestRender();
          },
          invalidate() {
            cache = undefined;
          },
        };
      },
      { blocked: { kind: "question", message: "Replace your text?" } },
    );
  }

  async function rewrite(ctx, mode?: string, original?: string) {
    const text = original ?? ctx.ui.getEditorText();
    if (text.trim() === "") {
      ctx.ui.notify("T-Rex: type something first", "info");
      return;
    }
    const args = ["text", "--json", "--app", "pi"];
    if (mode) args.push("--mode", mode);
    // A spinner above the editor while the model works.
    const what = mode && mode !== "auto" ? `rewriting as ${mode}…` : "rewriting what you typed…";
    let frame = 0;
    const spin = () => ctx.ui.setWidget("t-rex", [ctx.ui.theme.fg("accent", `${SPINNER[frame++ % SPINNER.length]} T-Rex  ${what}`)]);
    spin();
    const timer = setInterval(spin, 80);
    let out: Outcome;
    try {
      out = JSON.parse(await trex(args, text, ctx.cwd));
    } catch (e) {
      ctx.ui.notify(String(e?.message ?? e), "error");
      return;
    } finally {
      clearInterval(timer);
      ctx.ui.setWidget("t-rex", undefined);
    }
    if (!out.ok || out.result === undefined) {
      ctx.ui.notify(`T-Rex: ${out.error ?? "no result"}`, "error");
      return;
    }
    if (ctx.ui.getEditorText() !== text && original === undefined) {
      ctx.ui.notify("T-Rex: the text changed while it was rewritten; kept yours", "warning");
      return;
    }
    if (!out.preview) {
      put(ctx, text, out.result);
      return;
    }
    const choice = await review(ctx, out);
    if (choice === "replace") {
      put(ctx, text, out.result);
    } else if (choice === "edit") {
      const edited = await ctx.ui.editor("Edit, then replace", out.result);
      if (edited !== undefined && edited !== null) put(ctx, text, edited);
    } else if (choice === "mode") {
      const list = (await listModes(ctx.cwd)).filter((m) => m.name !== out.mode);
      const labels = list.map((m) => `${m.title} — ${m.description}`);
      const picked = await ctx.ui.select("Rewrite as", labels);
      const m = list[labels.indexOf(picked)];
      if (m) await rewrite(ctx, m.name, text);
    }
  }

  function undo(ctx) {
    if (!last) {
      ctx.ui.notify("T-Rex: nothing to undo", "info");
      return;
    }
    if (ctx.ui.getEditorText() !== last.after) {
      ctx.ui.notify("T-Rex: the text changed since the rewrite; undo by hand", "warning");
      return;
    }
    ctx.ui.setEditorText(last.before);
    last = undefined;
  }

  // The hook: t-rex in Rex asks for the editor's text, then hands back the
  // result, through files named by pi's process ID.
  pi.on("session_start", async (_event, ctx) => {
    if (!ctx.hasUI) return;
    try {
      fs.mkdirSync(HOOK_DIR, { recursive: true, mode: 0o700 });
      fs.writeFileSync(hookFile("pid"), "");
    } catch {
      return;
    }
    unsubscribe?.();
    unsubscribe = ctx.ui.onTerminalInput((data: string) => {
      if (data.includes(READ)) {
        try {
          fs.writeFileSync(hookFile("buffer.tmp"), ctx.ui.getEditorText());
          fs.renameSync(hookFile("buffer.tmp"), hookFile("buffer"));
        } catch {}
        return { consume: true };
      }
      if (data.includes(WRITE)) {
        try {
          const text = fs.readFileSync(hookFile("replace"), "utf8");
          fs.unlinkSync(hookFile("replace"));
          put(ctx, ctx.ui.getEditorText(), text);
        } catch {}
        return { consume: true };
      }
      return undefined;
    });
  });

  pi.on("session_shutdown", async () => {
    unsubscribe?.();
    unsubscribe = undefined;
    removeHookFiles();
  });
  process.once("exit", removeHookFiles);

  pi.registerShortcut("ctrl+alt+r", {
    description: "T-Rex: rewrite what you typed",
    handler: async (ctx) => rewrite(ctx),
  });

  pi.registerShortcut("ctrl+alt+shift+r", {
    description: "T-Rex: rewrite what you typed, in a mode you choose",
    handler: async (ctx) => {
      const list = await listModes(ctx.cwd);
      const canUndo = last !== undefined && ctx.ui.getEditorText() === last.after;
      const labels = [
        ...(canUndo ? ["Undo the last rewrite"] : []),
        "Auto — a prompt, as the text goes to pi",
        ...list.map((m) => `${m.title} — ${m.description}`),
      ];
      const picked = await ctx.ui.select("T-Rex: rewrite as", labels);
      if (picked === undefined) return;
      if (picked === "Undo the last rewrite") return undo(ctx);
      const m = list[labels.indexOf(picked) - (canUndo ? 2 : 1)];
      await rewrite(ctx, m?.name ?? "auto");
    },
  });
}
