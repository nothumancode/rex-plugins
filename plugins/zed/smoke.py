"""Exercise the packaged editor in a temporary session on the local Linux Rex server."""

import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import time


def rex(*args):
    result = subprocess.run(["rex", *args], capture_output=True, check=True, text=True)
    return result.stdout


def wait_for(condition, message):
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        if condition():
            return
        time.sleep(0.15)
    raise AssertionError(message)


def main():
    program = shutil.which("rex-zed")
    if not program:
        raise SystemExit("run from nix develop")
    with tempfile.TemporaryDirectory(prefix="rex-zed-test-") as work:
        root = Path(work)
        project = root / "project with spaces"
        project.mkdir()
        file = project / "sample.txt"
        file.write_text("first line\n")
        # The test exercises a trusted, disposable file. Leave the user's own
        # trust settings, extensions, keyring and recent projects untouched.
        settings_dir = root / "config/zed"
        settings_dir.mkdir(parents=True)
        (settings_dir / "settings.json").write_text(json.dumps({"session": {"trust_all_worktrees": True}}))
        session = json.loads(rex("new", "rex-zed-test", "--json", "--cwd", str(project),
                                 "--env", f"XDG_CONFIG_HOME={root / 'config'}",
                                 "--env", f"XDG_DATA_HOME={root / 'data'}",
                                 "--env", "GPUI_X11_SCALE_FACTOR=",
                                 "--shell=none", "--", "sh", "-c", 'read -r ready && exec "$@"',
                                 "sh", program, "--cell-mouse", "--", file.name))
        sid = session["session_id"]
        target = ["-s", sid, "-b", session["initial_windows"][0]["block_ids"][0]]

        def call(method, **args):
            return rex("block", "call", *target, method, json.dumps(args))

        try:
            log = root / "data/rex-zed/1/logs/Zed.log"
            # Start with the geometry of the Windows Rex pane that put whole
            # rows of controls between reachable click positions.
            call("resize", columns=110, rows=36, cell_width_px=13, cell_height_px=26)
            call("write", data="\n")
            wait_for(lambda: log.exists() and "Rendered first frame" in log.read_text(),
                     "Zed did not draw the editor")
            assert "GPUI_X11_SCALE_FACTOR: 1.625" in log.read_text(), "cell-sized controls were not applied"
            call("resize", columns=110, rows=36, cell_width_px=10, cell_height_px=20)
            wait_for(lambda: "1100x700" in rex("capture", *target), "resize did not reach the desktop")
            rex("send-key", *target, "escape", "ctrl+end")
            call("input", parts=[{"paste": "clipboard ✓\n"}, {"key": "a"}, {"key": "ctrl+s"}])
            wait_for(lambda: file.read_text().rstrip("\n") == "first line\nclipboard ✓\na",
                     "keyboard, Unicode paste or save failed")
            rex("send-key", *target, "ctrl+q")
            def pane_closed():
                if sid not in rex("session", "ls", "--json"):
                    return True
                return not json.loads(rex("window", "ls", "-s", sid, "--json")).get("windows")

            wait_for(pane_closed, "closing Zed left its pane alive")
        finally:
            if sid in rex("session", "ls", "--json"):
                rex("kill", sid)
    print("Rex pane resized, edited, pasted, saved and closed cleanly.")


if __name__ == "__main__":
    main()
