package secret

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"rex-plugins/t-rex/config"
)

// Keys you enter in t-rex (the Rex action, `t-rex providers key`) are kept
// apart from fnox, your environment and the config file: in the macOS
// Keychain, in the Secret Service on Linux (GNOME Keyring, KWallet), and
// otherwise in a file only you can read, in the state directory. A key
// never goes on a command line, where other programs could see it.

const service = "t-rex"

// Where says where Save puts keys on this machine.
func Where() string {
	switch {
	case runtime.GOOS == "darwin":
		return "the macOS Keychain"
	case secretTool():
		return "the Secret Service (your desktop's keyring)"
	default:
		return homeRel(keyDir())
	}
}

// Save keeps the provider's key, replacing any saved before.
func Save(name, key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("the key is empty")
	}
	if strings.ContainsAny(key, "\r\n") {
		return errors.New("a key is one line")
	}
	forget(name)
	switch {
	case runtime.GOOS == "darwin":
		// security -i reads its command from stdin, so the key is never
		// an argument.
		cmd := exec.Command("/usr/bin/security", "-i")
		cmd.Stdin = strings.NewReader("add-generic-password -U -s " + quote(service) + " -a " + quote(name) +
			" -l " + quote("T-Rex API key: "+name) + " -w " + quote(key) + "\n")
		out, err := cmd.CombinedOutput()
		if err != nil || len(bytes.TrimSpace(out)) > 0 {
			return errors.New("the Keychain refused the key: " + firstLine(string(out)))
		}
	case secretTool():
		cmd := exec.Command("secret-tool", "store", "--label=T-Rex API key: "+name, "service", service, "account", name)
		cmd.Stdin = strings.NewReader(key)
		if out, err := cmd.CombinedOutput(); err != nil {
			return errors.New("the keyring refused the key: " + firstLine(string(out)))
		}
	default:
		if err := os.MkdirAll(keyDir(), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(keyFile(name), []byte(key+"\n"), 0o600); err != nil {
			return err
		}
	}
	mu.Lock()
	delete(cache, name)
	mu.Unlock()
	return nil
}

// Saved returns the key saved for the provider, if there is one.
func Saved(name string) (string, bool) {
	var out []byte
	var err error
	switch {
	case runtime.GOOS == "darwin":
		out, err = exec.Command("/usr/bin/security", "find-generic-password", "-s", service, "-a", name, "-w").Output()
	case secretTool():
		out, err = exec.Command("secret-tool", "lookup", "service", service, "account", name).Output()
	default:
		out, err = os.ReadFile(keyFile(name))
	}
	k := strings.TrimSpace(string(out))
	return k, err == nil && k != ""
}

// Forget removes the saved key; it is not an error if there was none.
func Forget(name string) error {
	forget(name)
	if _, ok := Saved(name); ok {
		return errors.New("could not remove the saved key for " + name)
	}
	return nil
}

// ForgetCommand is a shell command that removes the saved key without
// t-rex, for after it is uninstalled.
func ForgetCommand(name string) string {
	switch {
	case runtime.GOOS == "darwin":
		return "security delete-generic-password -s " + service + " -a " + name
	case secretTool():
		return "secret-tool clear service " + service + " account " + name
	case runtime.GOOS == "windows":
		return "del \"" + keyFile(name) + "\""
	default:
		return "rm " + keyFile(name)
	}
}

func forget(name string) {
	switch {
	case runtime.GOOS == "darwin":
		_ = exec.Command("/usr/bin/security", "delete-generic-password", "-s", service, "-a", name).Run()
	case secretTool():
		_ = exec.Command("secret-tool", "clear", "service", service, "account", name).Run()
	default:
		_ = os.Remove(keyFile(name))
	}
	mu.Lock()
	delete(cache, name)
	mu.Unlock()
}

// Describe says where the provider's key comes from, for people.
func Describe(name string, p config.Provider) string { return Label(Source(name, p), p) }

// Label is Describe for a Source already found.
func Label(source string, p config.Provider) string {
	switch s := source; {
	case s == "":
		return "none"
	case s == "saved":
		return "saved in " + Where()
	case s == "config":
		return "in config.toml"
	case strings.HasPrefix(s, "$"):
		return "from " + s
	case s == "command":
		return "from `" + strings.Join(p.APIKeyCmd, " ") + "`"
	default:
		return s
	}
}

// Source says where the provider's key would come from, without running
// api_key_cmd: "saved", "config", "$NAME", "command" or "" for none.
func Source(name string, p config.Provider) string {
	switch {
	case p.Managed:
		return "none needed"
	case p.APIKey != "":
		return "config"
	}
	if _, ok := Saved(name); ok {
		return "saved"
	}
	if p.APIKeyEnv != "" && strings.TrimSpace(os.Getenv(p.APIKeyEnv)) != "" {
		return "$" + p.APIKeyEnv
	}
	if len(p.APIKeyCmd) > 0 {
		return "command"
	}
	return ""
}

func secretTool() bool {
	if runtime.GOOS != "linux" && runtime.GOOS != "freebsd" {
		return false
	}
	if _, err := exec.LookPath("secret-tool"); err != nil {
		return false
	}
	// Without a session bus there is no keyring to talk to, as on a
	// server reached over SSH.
	return os.Getenv("DBUS_SESSION_BUS_ADDRESS") != ""
}

func homeRel(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home+string(filepath.Separator)) {
		return "~" + p[len(home):]
	}
	return p
}

func keyDir() string             { return filepath.Join(config.StateDir(), "keys") }
func keyFile(name string) string { return filepath.Join(keyDir(), name) }

// quote is s as a word for `security -i`, which reads quotes and
// backslashes the way a shell does inside double quotes.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
