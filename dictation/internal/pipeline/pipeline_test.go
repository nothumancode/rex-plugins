package pipeline

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/modes"
)

// TestFinish runs the spoken commands and cleanup against a fake model.
func TestFinish(t *testing.T) {
	t.Setenv("T_REX_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct {
			Model    string `json:"model"`
			Messages []struct{ Role, Content string }
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if !strings.Contains(body.Messages[0].Content, "MODE: Email") {
			t.Errorf("wrong mode prompt: %s", body.Messages[0].Content[:200])
		}
		if !strings.Contains(body.Messages[1].Content, "<transcript>\ntell Sam hi\n</transcript>") {
			t.Errorf("transcript not stripped of commands: %s", body.Messages[1].Content)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Subject: Hi\n\nHi Sam"}}]}`))
	}))
	defer srv.Close()
	cfg, err := config.LoadFile(filepath.Join(t.TempDir(), "none.toml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Providers["fake"] = config.Provider{BaseURL: srv.URL, APIKey: "k"}
	cfg.LLM.Provider = "fake"
	set, _ := modes.Load(filepath.Join(t.TempDir(), "modes"))
	r := &Runner{Cfg: cfg, Modes: set}
	res, err := r.Finish(context.Background(), "Email mode, tell Sam hi, send it.", "generic")
	if err != nil {
		t.Fatal(err)
	}
	if res.Mode != "email" || !res.SpokenMode || !res.Submit || res.Text != "Subject: Hi\n\nHi Sam" || calls.Load() != 1 {
		t.Fatalf("result: %+v calls=%d", res, calls.Load())
	}
	// "send it" alone presses Enter without calling the model.
	res, err = r.Finish(context.Background(), "Send it.", "prompt")
	if err != nil || res.Text != "" || !res.Submit || calls.Load() != 1 {
		t.Fatalf("bare submit: %+v %v calls=%d", res, err, calls.Load())
	}
}
