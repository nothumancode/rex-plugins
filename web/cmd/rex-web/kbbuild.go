package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	web "rex-plugins/web"
	"rex-plugins/web/internal/config"
	"rex-plugins/web/internal/engine"
	"rex-plugins/web/internal/release"
)

// rex-web's kb is built from KittyBrowser's source at kbCommit, with
// rex-web's patches (web.KBPatches) applied, until KittyBrowser has them.
// The release workflow builds it for each kind of machine (rex-web build-kb)
// and rex-web install downloads it from the release; a machine with Rust
// builds it itself when the release's differs from what this rex-web asks
// for (a rex-web built from changed source).
const (
	kbRepo   = "https://github.com/graiz/KittyBrowser"
	kbCommit = "3e850d440df76afb804d0d20acbe8e5fa16dedee" // main after v0.3.0
	zigbuild = "cargo:cargo-zigbuild@0.23.4"
)

// kbPatches are the patches in the order they apply.
func kbPatches() (names []string, data [][]byte) {
	_ = fs.WalkDir(web.KBPatches, ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(name, ".patch") {
			names = append(names, name)
		}
		return nil
	})
	sort.Strings(names)
	for _, n := range names {
		b, _ := web.KBPatches.ReadFile(n)
		data = append(data, b)
	}
	return names, data
}

// kbStamp names the source a built kb comes from: KittyBrowser's commit and
// the patches. A built kb has it beside it, in kb.stamp, so installing again
// rebuilds kb only when rex-web's patches or the commit changed.
func kbStamp() string {
	h := sha256.New()
	names, data := kbPatches()
	for i := range names {
		fmt.Fprintf(h, "%s\n%d\n", names[i], len(data[i]))
		h.Write(data[i])
	}
	return fmt.Sprintf("%s %x", kbCommit[:12], h.Sum(nil)[:8])
}

// kbCurrent reports whether path is a kb built from the source this rex-web
// asks for.
func kbCurrent(path string) bool {
	b, err := os.ReadFile(path + ".stamp")
	return err == nil && strings.TrimSpace(string(b)) == kbStamp() && isExecutable(path)
}

func isExecutable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}

func cargoPath() string {
	if p := engine.LookPath("cargo"); p != "" {
		return p
	}
	return ""
}

// cantBuildKB says what this machine lacks to build kb for target (a Rust
// target triple; "" for this machine), or "" when it can.
func cantBuildKB(target string) string {
	if _, err := exec.LookPath("git"); err != nil {
		return "install git"
	}
	if cargoPath() == "" {
		return "install Rust (https://rustup.rs)"
	}
	switch {
	case target == "":
	case strings.HasSuffix(target, "-linux-musl"):
		if engine.LookPath("rustup") == "" {
			return "install Rust with rustup (https://rustup.rs)"
		}
		if !hasZigbuild() {
			if _, err := exec.LookPath("mise"); err != nil {
				return "install cargo-zigbuild and zig, or mise to fetch them"
			}
		}
	case strings.HasSuffix(target, "-apple-darwin"):
		if runtime.GOOS != "darwin" {
			return "build it on a Mac"
		}
	default:
		return "kb has no build for " + target
	}
	return ""
}

func hasZigbuild() bool {
	return exec.Command("cargo-zigbuild", "--version").Run() == nil && exec.Command("zig", "version").Run() == nil
}

// buildKB builds kb with rex-web's patches for target ("" for this machine)
// and writes it to out, with its stamp beside it. A Linux target gets a
// static kb (musl, through cargo-zigbuild), which runs on any Linux, NixOS
// and Alpine included.
func buildKB(target, out string) error {
	if why := cantBuildKB(target); why != "" {
		return errors.New("can't build kb here: " + why)
	}
	src := filepath.Join(config.CacheDir(), "KittyBrowser-patched")
	run := func(dir string, stdin []byte, name string, args ...string) error {
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		if stdin != nil {
			cmd.Stdin = bytes.NewReader(stdin)
		}
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s %s: %v", filepath.Base(name), strings.Join(args, " "), err)
		}
		return nil
	}
	if _, err := os.Stat(filepath.Join(src, ".git")); err != nil {
		fmt.Println("Getting KittyBrowser's source…")
		if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
			return err
		}
		if err := run("", nil, "git", "clone", "--quiet", kbRepo, src); err != nil {
			return err
		}
	}
	if exec.Command("git", "-C", src, "cat-file", "-e", kbCommit+"^{commit}").Run() != nil {
		if err := run(src, nil, "git", "fetch", "--quiet", "origin"); err != nil {
			return err
		}
	}
	if err := run(src, nil, "git", "checkout", "--quiet", "--force", kbCommit); err != nil {
		return err
	}
	if err := run(src, nil, "git", "clean", "--quiet", "-fd"); err != nil {
		return err
	}
	names, data := kbPatches()
	for i := range names {
		if err := run(src, data[i], "git", "apply", "-"); err != nil {
			return fmt.Errorf("%s doesn't apply to KittyBrowser %s: %v", names[i], kbCommit[:12], err)
		}
	}

	cargo := cargoPath()
	path := filepath.Dir(cargo) + string(os.PathListSeparator) + os.Getenv("PATH")
	var argv []string
	built := filepath.Join(src, "target", "release", "kb")
	switch {
	case target == "":
		argv = []string{cargo, "build"}
	case strings.HasSuffix(target, "-linux-musl"):
		_ = exec.Command(engine.LookPath("rustup"), "target", "add", target).Run()
		if hasZigbuild() {
			argv = []string{cargo, "zigbuild", "--target", target}
		} else {
			argv = []string{"mise", "x", zigbuild, "zig", "--", "cargo", "zigbuild", "--target", target}
		}
		built = filepath.Join(src, "target", target, "release", "kb")
	default: // *-apple-darwin
		if r := engine.LookPath("rustup"); r != "" {
			_ = exec.Command(r, "target", "add", target).Run()
		}
		argv = []string{cargo, "build", "--target", target}
		built = filepath.Join(src, "target", target, "release", "kb")
	}
	argv = append(argv, "--release", "--locked", "--quiet", "--manifest-path", filepath.Join(src, "Cargo.toml"))
	if target == "" {
		fmt.Println("Building kb with rex-web's patches (a minute or two the first time)…")
	} else {
		fmt.Printf("Building kb with rex-web's patches for %s (a minute or two the first time)…\n", target)
	}
	// Rust's warnings about kb's own code are noise here: the output shows
	// only when the build fails.
	var log bytes.Buffer
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "PATH="+path)
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Run(); err != nil {
		os.Stderr.Write(log.Bytes())
		return fmt.Errorf("building kb: %v", err)
	}
	b, err := os.ReadFile(built)
	if err != nil {
		return err
	}
	if err := writeFile(out, string(b), 0o755); err != nil {
		return err
	}
	return writeFile(out+".stamp", kbStamp()+"\n", 0o644)
}

var theRelease *release.Release

// openRelease opens the release of this rex-web's version, once.
func openRelease() (*release.Release, error) {
	if theRelease != nil {
		return theRelease, nil
	}
	r, err := release.Open(version, "rex-web/"+version)
	if err != nil {
		return nil, err
	}
	theRelease = r
	return r, nil
}

// kbFor puts kb with rex-web's patches for platform (as release.Platform
// names it) at out, with its stamp at out+".stamp": the release's, or one
// built here for target (a Rust target triple, "" for this machine) when
// the release's comes from other patches and this machine can build one.
// It says where the kb came from.
func kbFor(platform, target, out string) (string, error) {
	want, why := kbStamp(), cantBuildKB(target)
	rel, err := openRelease()
	if err == nil {
		var stamp string
		stamp, err = rel.Text("kb.stamp")
		switch {
		case err != nil:
		case !rel.Has("kb-" + platform):
			err = fmt.Errorf("rex-web %s's release has no kb for %s", version, platform)
		case stamp == want || why != "":
			fmt.Printf("Getting kb for %s from rex-web %s's release…\n", platform, version)
			var p string
			if p, err = rel.Fetch("kb-" + platform); err != nil {
				break
			}
			b, err := os.ReadFile(p)
			if err == nil {
				err = writeFile(out, string(b), 0o755)
			}
			if err == nil {
				err = writeFile(out+".stamp", stamp+"\n", 0o644)
			}
			if err != nil {
				return "", err
			}
			from := "from rex-web " + version + "'s release"
			if stamp != want {
				from += "; this rex-web, built from changed source, has other patches, which a kb built here would have (" + why + ")"
			}
			return from, nil
		}
	}
	if why == "" {
		if err := buildKB(target, out); err != nil {
			return "", err
		}
		return "built here", nil
	}
	return "", fmt.Errorf("%v; to build one here instead, %s", err, why)
}

const buildKBUsage = `usage: rex-web build-kb [--target TRIPLE] --out FILE

Builds kb from KittyBrowser's source with rex-web's patches, as the release
workflow does, for TRIPLE (a Rust target such as x86_64-unknown-linux-musl;
default this machine), and writes it to FILE, with FILE.stamp beside it.
Needs git and Rust; Linux targets also cargo-zigbuild and zig, or mise.
`

func runBuildKB(args []string) int {
	var target, out string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-h" || a == "--help" || a == "help":
			fmt.Print(buildKBUsage)
			return 0
		case (a == "--target" || a == "--out") && i+1 < len(args):
			i++
			if a == "--target" {
				target = args[i]
			} else {
				out = args[i]
			}
		default:
			fmt.Fprint(os.Stderr, buildKBUsage)
			return 2
		}
	}
	if out == "" {
		fmt.Fprint(os.Stderr, buildKBUsage)
		return 2
	}
	if err := buildKB(target, out); err != nil {
		return fail("%v", err)
	}
	fmt.Printf("ok    %s (%s)\n", out, kbStamp())
	return 0
}
