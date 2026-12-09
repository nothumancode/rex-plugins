"""Run one Zed desktop inside the calling terminal."""

import argparse
from contextlib import ExitStack, suppress
import fcntl
import itertools
import os
from pathlib import Path
import secrets
import select
import signal
import shutil
import struct
import subprocess
import sys
import tempfile
import termios
import time


def acquire_profile(stack):
    """Each live Zed needs its own CLI socket. Reuse profiles after exit."""
    data = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local/share")
    config = Path(os.environ.get("XDG_CONFIG_HOME") or Path.home() / ".config") / "zed"
    config.mkdir(mode=0o700, parents=True, exist_ok=True)
    for index in itertools.count(1):
        profile = data / "rex-zed" / str(index)
        profile.mkdir(mode=0o700, parents=True, exist_ok=True)
        lock = (profile / "lock").open("a")
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            lock.close()
            continue
        stack.enter_context(lock)
        if not (profile / "config").exists():
            (profile / "config").symlink_to(config, target_is_directory=True)
        return profile


def write_xauthority(path, display):
    # FamilyWild matches the abstract and filesystem forms of a local display.
    fields = [b"", str(display).encode(), b"MIT-MAGIC-COOKIE-1", secrets.token_bytes(16)]
    path.write_bytes(b"\xff\xff" + b"".join(struct.pack(">H", len(f)) + f for f in fields))
    path.chmod(0o600)


def stop(process):
    if process.poll() is None:
        process.terminate()
        try:
            process.wait(timeout=2)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait()


def run(paths, cell_mouse, client_cell):
    if not (sys.stdin.isatty() and sys.stdout.isatty()):
        raise RuntimeError("open rex-zed in a Rex terminal pane")
    with ExitStack() as stack:
        profile = acquire_profile(stack)
        runtime = Path(stack.enter_context(tempfile.TemporaryDirectory(prefix="rex-zed-", dir="/tmp")))
        env = os.environ.copy()
        for name in ("WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DBUS_STARTER_ADDRESS", "DESKTOP_STARTUP_ID"):
            env.pop(name, None)
        env.update(
            XAUTHORITY=str(runtime / "Xauthority"),
            XDG_RUNTIME_DIR=str(runtime),
            DBUS_SESSION_BUS_ADDRESS=f"unix:path={runtime}/bus",
            XDG_SESSION_TYPE="x11",
            XDG_CURRENT_DESKTOP="rex-zed",
            GDK_BACKEND="x11",
            ZED_ALLOW_EMULATED_GPU="1",
            XDG_DATA_DIRS=env["REX_ZED_DATA_DIRS"] + ":" + (env.get("XDG_DATA_DIRS") or "/usr/local/share:/usr/share"),
            VK_DRIVER_FILES=env.get("VK_DRIVER_FILES") or env["REX_ZED_LAVAPIPE"],
        )
        keyrings = profile / "keyring-data"
        keyring_mode = env.get("REX_ZED_KEYRING", "persistent" if keyrings.exists() else "session")
        if keyring_mode not in ("session", "persistent"):
            raise RuntimeError("set REX_ZED_KEYRING to session or persistent")
        env["REX_ZED_KEYRING_DATA"] = str(keyrings if keyring_mode == "persistent" else runtime / "keyring-data")
        Path(env["REX_ZED_KEYRING_DATA"]).mkdir(mode=0o700, exist_ok=True)

        # Keep stdout exclusively for the terminal protocol. Retain the last
        # launch log alongside Zed's own logs, including on startup failure.
        log_path = profile / "desktop.log"
        log = stack.enter_context(log_path.open("wb"))

        def start(argv, *, interactive=False, **kwargs):
            proc = subprocess.Popen(
                argv, env=env, stdin=None if interactive else subprocess.DEVNULL,
                stdout=None if interactive else log, stderr=log, **kwargs,
            )
            stack.callback(stop, proc)
            return proc

        # Linux abstract X sockets also work on WSL with read-only /tmp/.X11-unix.
        # A high display number avoids shadowing a filesystem-only WSLg display.
        display_num = 100 + secrets.randbelow(30000)
        env["DISPLAY"] = f":{display_num}"
        write_xauthority(Path(env["XAUTHORITY"]), display_num)
        rfd, wfd = os.pipe()
        with os.fdopen(rfd, "rb") as ready, os.fdopen(wfd, "wb") as notify:
            server = start([
                "Xvnc", env["DISPLAY"], "-displayfd", str(wfd), "-auth", env["XAUTHORITY"],
                "-nolisten", "tcp", "-nolisten", "unix", "-geometry", "1024x640", "-depth", "24",
                "-rfbport", "-1", "-rfbunixpath", str(runtime / "rfb"), "-SecurityTypes", "None",
                "-desktop", "Zed", "-SendPrimary=0", "-SetPrimary=1", "-MaxCutText=16777216",
            ], pass_fds=(wfd,))
            notify.close()
            if not select.select([ready], [], [], 10)[0] or ready.readline().strip() != str(display_num).encode():
                raise RuntimeError(f"the private display failed to start. See {log_path}")

        bus = start(["dbus-daemon", "--session", "--nofork", "--nopidfile", "--address=" + env["DBUS_SESSION_BUS_ADDRESS"]])
        wm = start(["openbox", "--sm-disable", "--config-file", str(Path(__file__).with_name("openbox.xml"))])
        for _ in range(100):
            root = subprocess.run(["xprop", "-root", "_NET_SUPPORTING_WM_CHECK"], env=env,
                                  stdout=subprocess.PIPE, stderr=log)
            if b"window id #" in root.stdout and (runtime / "bus").is_socket():
                break
            if wm.poll() is not None or bus.poll() is not None:
                raise RuntimeError(f"the desktop failed to start. See {log_path}")
            time.sleep(0.05)
        else:
            raise RuntimeError(f"the desktop did not become ready. See {log_path}")

        if keyring_mode == "session":
            # A fresh keyring otherwise asks for a password on every empty
            # credential lookup at startup. The session collection is in RAM.
            subprocess.run([
                "dbus-send", "--session", "--print-reply", "--reply-timeout=6000",
                "--dest=org.freedesktop.secrets", "/org/freedesktop/secrets",
                "org.freedesktop.Secret.Service.SetAlias", "string:default",
                "objpath:/org/freedesktop/secrets/collection/session",
            ], env=env, stdout=log, stderr=log, check=True)

        saved_tty = termios.tcgetattr(0)

        def restore_tty():
            with suppress(termios.error):
                termios.tcsetattr(0, termios.TCSANOW, saved_tty)

        stack.callback(restore_tty)
        viewer_args = ["desktui", "--transfer", "staged", "--client-cursor", "--prefix", "g",
                       "unix:" + str(runtime / "rfb")]
        if cell_mouse and not client_cell and not env.get("GPUI_X11_SCALE_FACTOR"):
            # Use the renderer's actual terminal probe. WSL's winsize ioctl can
            # report zero pixels even when Rex is displaying a high-DPI pane.
            read_fd, write_fd = os.pipe()
            with os.fdopen(read_fd, "rb") as measured, os.fdopen(write_fd, "wb") as report:
                viewer = start([*viewer_args, "--report-cell-size", f"/dev/fd/{write_fd}"],
                               interactive=True, pass_fds=(write_fd,))
                report.close()
                if not select.select([measured], [], [], 10)[0] or not (size := measured.readline()):
                    raise RuntimeError(f"the renderer did not report its cell size. See {log_path}")
            client_cell = tuple(map(int, size.split()))
        else:
            viewer = start(viewer_args, interactive=True)
        if client_cell and not env.get("GPUI_X11_SCALE_FACTOR"):
            # Zed's compact buttons are about 16 logical pixels across. Give
            # even these targets a reachable cell center in both dimensions.
            cell_w, cell_h = client_cell
            env["GPUI_X11_SCALE_FACTOR"] = str(max(1, cell_w / 16, cell_h / 16))
        editor = start([env["REX_ZED_EDITOR"], "--user-data-dir", str(profile), "--", *paths])
        try:
            while editor.poll() is None and viewer.poll() is None:
                if server.poll() is not None or wm.poll() is not None:
                    raise RuntimeError(f"the private display stopped. See {log_path}")
                time.sleep(0.1)
            if viewer.returncode not in (None, 0):
                raise RuntimeError(f"the terminal renderer exited ({viewer.returncode}). See {log_path}")
            if editor.returncode not in (None, 0):
                raise RuntimeError(f"Zed exited ({editor.returncode}). See {log_path} and {profile}/logs/Zed.log")
        finally:
            # The disconnect lets the viewer drop its terminal guard, including
            # its keyboard mode, images and alternate screen, before we return.
            stop(editor)
            stop(server)
            with suppress(subprocess.TimeoutExpired):
                viewer.wait(timeout=2)
            stop(viewer)


def install_action(config_dir):
    """Load the packaged Lua action alongside the user's existing Rex actions."""
    config_dir.mkdir(parents=True, exist_ok=True)
    source = Path(__file__).resolve().parents[2] / "share/rex/rex-zed.lua"
    target = config_dir / "rex-zed.lua"
    if not target.exists() or source.read_bytes() != target.read_bytes():
        shutil.copyfile(source, target)
    init = config_dir / "init.lua"
    marker = "-- rex-zed: begin"
    prior = init.read_bytes() if init.exists() else b""
    if marker.encode() not in prior.splitlines():
        newline = b"\r\n" if b"\r\n" in prior else b"\n"
        loader = [
            marker, "do",
            r'  local dir = debug.getinfo(1, "S").source:gsub("^@", ""):match("^(.*)[/\\]") or "."',
            '  dofile(dir .. "/rex-zed.lua")', "end", "-- rex-zed: end", "",
        ]
        with init.open("ab") as f:
            f.write((newline if prior else b"") + newline.join(line.encode() for line in loader))
    print(f"Installed Zed: Open Editor in {init}")


def main():
    parser = argparse.ArgumentParser(prog="rex-zed", description=__doc__)
    parser.add_argument("--version", action="version", version="%(prog)s " + os.environ.get("REX_ZED_VERSION", "development"))
    parser.add_argument("paths", nargs="*", help="file, directory or file:line:column")
    parser.add_argument("--cell-mouse", action="store_true",
                        help="size Zed controls for a client that reports cell-centered clicks")
    parser.add_argument("--client-cell", nargs=2, type=int, metavar=("WIDTH", "HEIGHT"),
                        help="size controls using the launching pane's cell dimensions in pixels")
    config = Path(os.environ.get("XDG_CONFIG_HOME") or Path.home() / ".config") / "rex"
    parser.add_argument("--install-action", nargs="?", type=Path, const=config, metavar="REX_CONFIG_DIR",
                        help="install the Rex palette action in this configuration directory")
    args = parser.parse_args()
    if args.client_cell and min(args.client_cell) <= 0:
        parser.error("--client-cell requires positive pixel dimensions")
    if args.install_action:
        install_action(args.install_action)
        return

    def interrupted(signum, _frame):
        raise SystemExit(128 + signum)

    for sig in (signal.SIGHUP, signal.SIGTERM):
        signal.signal(sig, interrupted)
    try:
        wsl_rex = os.environ.get("WSL_DISTRO_NAME") and os.environ.get("TERM_PROGRAM", "").lower() == "rex"
        run(args.paths or ["."], args.cell_mouse or wsl_rex, args.client_cell)
    except (RuntimeError, OSError, subprocess.SubprocessError) as exc:
        sys.exit(f"rex-zed: {exc}")


if __name__ == "__main__":
    main()
