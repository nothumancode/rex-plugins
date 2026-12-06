package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaults(t *testing.T) {
	c, err := LoadFile(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.DefaultMode != "auto" || c.LLM.Model == "" || !c.Preview || len(c.Capture.LineEditors) == 0 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if len(c.Auto.Rules) < 3 || c.Auto.Fallback != "generic" {
		t.Fatalf("auto rules missing: %+v", c.Auto)
	}
}

func TestAddedDefaults(t *testing.T) {
	saved := extra
	defer func() { extra = saved }()
	AddDefaults("voice_mode_switch = true\n[transcription]\nprovider = \"local\"\nvocabulary = [\"rex\", \"Tomas\"]\n[providers.local]\nmanaged = true\n")
	c, err := LoadFile(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !c.VoiceModeSwitch || c.LLM.Model == "" {
		t.Fatalf("defaults not layered: %+v", c)
	}
	p, err := c.ProviderFor("local")
	if err != nil || !p.Managed || p.BaseURL != "http://127.0.0.1:0/v1" {
		t.Fatalf("local provider: %+v %v", p, err)
	}
	words := strings.Join(c.Words(), ",")
	if !strings.HasPrefix(words, "Rex,") || !strings.HasSuffix(words, ",Tomas") || strings.Count(strings.ToLower(words), "rex") != 1 {
		t.Fatalf("vocabulary not merged without duplicates: %s", words)
	}
}

func TestUserFileMergesProviders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	data := `
default_mode = "prompt"
[llm]
provider = "openrouter"
model = "openai/gpt-6.2-sol"
[providers.openrouter]
api_key_env = "MY_KEY"
[providers.groq]
base_url = "https://api.groq.com/openai/v1"
api_key_env = "GROQ_API_KEY"
`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	or := c.Providers["openrouter"]
	if or.APIKeyEnv != "MY_KEY" || or.BaseURL != "https://openrouter.ai/api/v1" || len(or.APIKeyCmd) == 0 {
		t.Fatalf("openrouter not merged with its defaults: %+v", or)
	}
	if c.Providers["groq"].BaseURL == "" || c.Providers["openai"].BaseURL == "" {
		t.Fatal("providers lost")
	}
	if c.DefaultMode != "prompt" || c.LLM.Model == "" {
		t.Fatalf("settings: %+v", c)
	}
	if len(c.Auto.Rules) == 0 {
		t.Fatal("default auto rules should remain when the file sets none")
	}
}

func TestValidate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	_ = os.WriteFile(path, []byte("[llm]\nprovider = \"nope\"\n"), 0o644)
	if _, err := LoadFile(path); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("want an error naming the provider, got %v", err)
	}
}

func TestSetDefaultModeKeepsComments(t *testing.T) {
	t.Setenv("T_REX_CONFIG_DIR", t.TempDir())
	if _, _, err := WriteDefault(); err != nil {
		t.Fatal(err)
	}
	if err := SetDefaultMode("email"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(FilePath())
	if !strings.Contains(string(data), `default_mode = "email"`) || !strings.Contains(string(data), "# Settings for t-rex and rex-dictate.") {
		t.Fatalf("file not updated in place:\n%s", data)
	}
	c, err := Load()
	if err != nil || c.DefaultMode != "email" {
		t.Fatalf("reload: %v %v", c.DefaultMode, err)
	}
}
