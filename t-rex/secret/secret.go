// Package secret finds a provider's API key without ever printing it.
package secret

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/sys"
)

var (
	mu    sync.Mutex
	cache = map[string]string{}
)

// Key returns the provider's API key: api_key, then a key saved with
// Save, then the api_key_env variable, then the output of api_key_cmd run
// in the config directory.
// A managed local provider needs none. Keys are remembered for the life of
// the process, so they can be looked up early, while the user speaks.
func Key(ctx context.Context, name string, p config.Provider) (string, error) {
	mu.Lock()
	k, ok := cache[name]
	mu.Unlock()
	if ok {
		return k, nil
	}
	k, err := lookup(ctx, name, p)
	if err == nil {
		mu.Lock()
		cache[name] = k
		mu.Unlock()
	}
	return k, err
}

func lookup(ctx context.Context, name string, p config.Provider) (string, error) {
	if p.Managed {
		return "", nil
	}
	if p.APIKey != "" {
		return p.APIKey, nil
	}
	if k, ok := Saved(name); ok {
		return k, nil
	}
	if p.APIKeyEnv != "" {
		if v := strings.TrimSpace(os.Getenv(p.APIKeyEnv)); v != "" {
			return v, nil
		}
	}
	if len(p.APIKeyCmd) > 0 {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		bin := sys.LookPath(p.APIKeyCmd[0])
		if bin == "" {
			bin = p.APIKeyCmd[0]
		}
		cmd := exec.CommandContext(ctx, bin, p.APIKeyCmd[1:]...)
		cmd.Dir = config.Dir()
		if _, err := os.Stat(cmd.Dir); err != nil {
			cmd.Dir = ""
		}
		cmd.Env = sys.Env()
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		if v := strings.TrimSpace(out.String()); err == nil && v != "" {
			return v, nil
		}
		msg := firstLine(errb.String())
		if err != nil && msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("providers.%s: no key: $%s is not set and `%s` failed: %s",
			name, p.APIKeyEnv, strings.Join(p.APIKeyCmd, " "), msg)
	}
	if p.APIKeyEnv != "" {
		return "", fmt.Errorf("providers.%s: no key: $%s is not set", name, p.APIKeyEnv)
	}
	return "", nil
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			if len(line) > 200 {
				line = line[:200] + "…"
			}
			return line
		}
	}
	return ""
}
