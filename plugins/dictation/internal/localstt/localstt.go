// Package localstt runs the local transcription server: it starts it on
// demand, in the background, and lets it exit by itself when idle. On Apple
// silicon it runs the model with MLX; elsewhere with ONNX Runtime (Parakeet)
// or CTranslate2 (Whisper).
package localstt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	dictation "rex-plugins/dictation"
	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/proc"
	"rex-plugins/t-rex/sys"
)

type Health struct {
	OK      bool   `json:"ok"`
	Ready   bool   `json:"ready"`
	Model   string `json:"model"`
	Backend string `json:"backend"`
	Error   string `json:"error"`
}

// Plan is how the server runs a model on this machine.
type Plan struct {
	Backend string // mlx, onnx or faster-whisper
	Model   string // the name the backend loads
	Package string // what uv installs
}

func whisper(name string) bool { return strings.Contains(strings.ToLower(name), "whisper") }

// Resolve turns the [local] settings into a plan for this machine. A model
// can be named plainly, as parakeet-tdt-0.6b-v3 or whisper-large-v3-turbo,
// and each backend finds its own build of it; a full repository name, such
// as mlx-community/whisper-large-v3-turbo, is used as given where it fits.
func Resolve(l config.Local) Plan {
	name := l.Model
	if name == "" {
		name = "parakeet-tdt-0.6b-v3"
	}
	repo, base := "", name
	if i := strings.LastIndex(name, "/"); i >= 0 {
		repo, base = name[:i], name[i+1:]
	}
	backend := l.Backend
	if backend == "" || backend == "auto" {
		switch {
		case runtime.GOOS == "darwin" && runtime.GOARCH == "arm64":
			backend = "mlx"
		case whisper(name):
			backend = "faster-whisper"
		default:
			backend = "onnx"
		}
	}
	switch backend {
	case "mlx":
		if repo == "" {
			name = "mlx-community/" + base
		}
		if whisper(name) {
			return Plan{backend, name, "mlx-whisper"}
		}
		return Plan{backend, name, "parakeet-mlx"}
	case "faster-whisper":
		if repo == "" || repo == "mlx-community" {
			name = strings.TrimPrefix(base, "whisper-")
		}
		return Plan{backend, name, "faster-whisper"}
	default:
		if repo == "" || repo == "mlx-community" {
			name = base
			if strings.HasPrefix(base, "parakeet") {
				name = "nemo-" + base
			}
		}
		return Plan{"onnx", name, "onnx-asr[cpu,hub]"}
	}
}

func root(c *config.Config) string { return strings.TrimSuffix(c.LocalURL(), "/v1") }

// Check asks a running server how it is.
func Check(ctx context.Context, c *config.Config) (Health, error) {
	var h Health
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, root(c)+"/health", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return h, err
	}
	defer resp.Body.Close()
	return h, json.NewDecoder(resp.Body).Decode(&h)
}

func LogPath() string { return filepath.Join(config.DictationStateDir(), "local-server.log") }
func pidPath() string { return filepath.Join(config.DictationStateDir(), "local-server.pid") }

// Start launches the server unless one is already answering. It returns at
// once; the model loads in the background.
func Start(ctx context.Context, c *config.Config) error {
	plan := Resolve(c.Local)
	if h, err := Check(ctx, c); err == nil {
		if h.Model != "" && h.Model != plan.Model {
			_ = Stop()
		} else {
			return nil
		}
	}
	uv := sys.LookPath("uv")
	if uv == "" {
		return errors.New("local transcription needs uv: see https://docs.astral.sh/uv/getting-started/installation/")
	}
	dir := config.DictationStateDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	script := filepath.Join(dir, "local-server.py")
	if err := os.WriteFile(script, []byte(dictation.LocalServer), 0o644); err != nil {
		return err
	}
	logf, err := os.OpenFile(LogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer logf.Close()
	python := c.Local.Python
	if python == "" {
		python = "3.12"
	}
	cmd := exec.Command(uv, "run", "--no-project", "--quiet", "--python", python,
		"--with", plan.Package, "python", "-I", script, "--backend", plan.Backend,
		"--model", plan.Model, "--host", c.Local.Host,
		"--port", fmt.Sprint(c.Local.Port), "--idle-minutes", fmt.Sprint(c.Local.IdleMinutes))
	cmd.Dir = dir
	cmd.Env = sys.Env()
	cmd.Stdout, cmd.Stderr = logf, logf
	// Detached, so it outlives the pane that started it.
	proc.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = os.WriteFile(pidPath(), []byte(fmt.Sprint(cmd.Process.Pid)), 0o644)
	return cmd.Process.Release()
}

// WaitReady starts the server if needed and waits until its model has loaded.
func WaitReady(ctx context.Context, c *config.Config) error {
	if err := Start(ctx, c); err != nil {
		return err
	}
	for {
		h, err := Check(ctx, c)
		if err == nil && h.Error != "" {
			return fmt.Errorf("local server: %s (log: %s)", h.Error, LogPath())
		}
		if err == nil && h.Ready {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("local server is not ready yet (log: %s): %w", LogPath(), ctx.Err())
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// Stop ends the server rex-dictate started.
func Stop() error {
	data, err := os.ReadFile(pidPath())
	if err != nil {
		return nil
	}
	var pid int
	if _, err := fmt.Sscan(string(data), &pid); err != nil || pid <= 0 {
		return nil
	}
	_ = os.Remove(pidPath())
	// uv runs Python as a child: end them both.
	_ = proc.KillTree(pid)
	return nil
}
