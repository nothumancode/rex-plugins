package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `default_mode = "email"
# Comment at the top.

vocabulary = ["Tomas"]

[transcription]
# provider = "openai"

[llm]
# provider = "openai"
# model = "gpt-6.2-sol"
# reasoning_effort = "low"

# Another OpenAI-compatible API:
# [providers.mine]
# base_url = "https://api.example.com/v1"
`

func TestSetUncommentsInPlace(t *testing.T) {
	got := SetIn(sample, "llm", "model", Quote("gpt-6.2-astra"))
	if !strings.Contains(got, "[llm]\n# provider = \"openai\"\nmodel = \"gpt-6.2-astra\"\n# reasoning_effort") {
		t.Fatalf("model not set in place:\n%s", got)
	}
	// Setting it again replaces the live line.
	again := SetIn(got, "llm", "model", Quote("x"))
	if strings.Count(again, "model = ") != 1 || !strings.Contains(again, `model = "x"`) {
		t.Fatalf("second set:\n%s", again)
	}
}

func TestSetStopsAtExampleTable(t *testing.T) {
	// base_url in [llm] must not take the example's commented line.
	got := SetIn(sample, "llm", "timeout_seconds", "30")
	if !strings.Contains(got, "# reasoning_effort = \"low\"\ntimeout_seconds = 30\n") {
		t.Fatalf("not after the last setting:\n%s", got)
	}
	if !strings.Contains(got, "# base_url = \"https://api.example.com/v1\"") {
		t.Fatalf("example changed:\n%s", got)
	}
}

func TestSetNewTableAndRemove(t *testing.T) {
	got := SetIn(sample, "providers.groq", "base_url", Quote("https://api.groq.com/openai/v1"))
	if !strings.HasSuffix(got, "\n[providers.groq]\nbase_url = \"https://api.groq.com/openai/v1\"\n") {
		t.Fatalf("new table:\n%s", got)
	}
	got = SetIn(got, "providers.groq", "api_key_env", Quote("GROQ_API_KEY"))
	if !strings.Contains(got, "base_url = \"https://api.groq.com/openai/v1\"\napi_key_env = \"GROQ_API_KEY\"") {
		t.Fatalf("second key:\n%s", got)
	}
	back := RemoveTableIn(got, "providers.groq")
	if strings.Contains(back, "groq") || !strings.Contains(back, "# [providers.mine]") {
		t.Fatalf("remove:\n%s", back)
	}
}

func TestSetTopLevel(t *testing.T) {
	got := SetIn(sample, "", "rewrite_mode", Quote("auto"))
	if !strings.Contains(got, "vocabulary = [\"Tomas\"]\nrewrite_mode = \"auto\"\n") {
		t.Fatalf("top level:\n%s", got)
	}
	if got := SetIn(sample, "", "default_mode", Quote("generic")); !strings.HasPrefix(got, "default_mode = \"generic\"\n") {
		t.Fatalf("replace top level:\n%s", got)
	}
}

func TestUnset(t *testing.T) {
	got := UnsetIn(SetIn(sample, "llm", "model", Quote("x")), "llm", "model")
	if !strings.Contains(got, `# model = "x"`) {
		t.Fatalf("unset:\n%s", got)
	}
}

func TestQuote(t *testing.T) {
	if got := Quote(`a"b\c` + "\n"); got != `"a\"b\\c\n"` {
		t.Fatalf("got %s", got)
	}
}

func TestEditKeepsAWorkingFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("T_REX_CONFIG_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}
	if FilePath() != filepath.Join(dir, "config.toml") {
		t.Skip("config dir is not overridable here")
	}
	if err := Set("llm", "model", Quote("gpt-x")); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil || c.LLM.Model != "gpt-x" {
		t.Fatalf("load: %v %+v", err, c.LLM)
	}
	// A value that would not parse is refused and the file kept.
	if err := Set("llm", "model", "not toml ["); err == nil {
		t.Fatal("want an error")
	}
	if c, _ := Load(); c.LLM.Model != "gpt-x" {
		t.Fatalf("file changed: %+v", c.LLM)
	}
}
