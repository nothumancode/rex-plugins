// Package config loads the configuration t-rex and rex-dictate share: the
// embedded defaults, with the user's config.toml laid over them.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/BurntSushi/toml"

	trex "rex-plugins/t-rex"
)

// Provider is one OpenAI-compatible API.
type Provider struct {
	BaseURL   string            `toml:"base_url"`
	APIKey    string            `toml:"api_key"`
	APIKeyEnv string            `toml:"api_key_env"`
	APIKeyCmd []string          `toml:"api_key_cmd"`
	STTAPI    string            `toml:"stt_api"` // "openai" (default) or "vercel"
	STTURL    string            `toml:"stt_url"`
	Headers   map[string]string `toml:"headers"`
	Managed   bool              `toml:"managed"` // the local server rex-dictate runs
}

type Transcription struct {
	Provider       string   `toml:"provider"`
	Model          string   `toml:"model"`
	Language       string   `toml:"language"`
	Vocabulary     []string `toml:"vocabulary"` // older place for the top-level vocabulary
	TimeoutSeconds int      `toml:"timeout_seconds"`
}

type LLM struct {
	Provider             string   `toml:"provider"`
	Model                string   `toml:"model"`
	ReasoningEffort      string   `toml:"reasoning_effort"`
	Temperature          *float64 `toml:"temperature"`
	StyleModel           string   `toml:"style_model"`
	StyleReasoningEffort string   `toml:"style_reasoning_effort"`
	TimeoutSeconds       int      `toml:"timeout_seconds"`
}

type Local struct {
	Model       string `toml:"model"`
	Backend     string `toml:"backend"` // auto, mlx, onnx or faster-whisper
	Host        string `toml:"host"`
	Port        int    `toml:"port"`
	Python      string `toml:"python"`
	IdleMinutes int    `toml:"idle_minutes"`
}

type AutoRule struct {
	Match []string `toml:"match"`
	Mode  string   `toml:"mode"`
}

type Auto struct {
	Fallback string     `toml:"fallback"`
	Rules    []AutoRule `toml:"rules"`
}

// Capture says how t-rex finds the text you wrote in a pane.
type Capture struct {
	// LineEditors are programs whose input line the start-of-line key
	// (ctrl+a, or Home in PowerShell) reaches.
	LineEditors []string `toml:"line_editors"`
	// MarkMinutes is how long a mark waits for the second press.
	MarkMinutes int `toml:"mark_minutes"`
}

type Config struct {
	DefaultMode     string              `toml:"default_mode"`
	RewriteMode     string              `toml:"rewrite_mode"`
	Vocabulary      []string            `toml:"vocabulary"`
	Preview         bool                `toml:"preview"`
	Capture         Capture             `toml:"capture"`
	VoiceModeSwitch bool                `toml:"voice_mode_switch"`
	SubmitPhrases   []string            `toml:"submit_phrases"`
	ContextLines    int                 `toml:"context_lines"`
	Clipboard       bool                `toml:"clipboard"`
	MaxSeconds      int                 `toml:"max_seconds"`
	AutoStopSilence float64             `toml:"auto_stop_silence"`
	Transcription   Transcription       `toml:"transcription"`
	LLM             LLM                 `toml:"llm"`
	Local           Local               `toml:"local"`
	Auto            Auto                `toml:"auto"`
	Providers       map[string]Provider `toml:"providers"`

	// Path is the file the user's settings came from; it may not exist.
	Path string `toml:"-"`
}

// Dir is where configuration, modes, and the style profile live: on Windows
// %AppData%\t-rex; elsewhere $XDG_CONFIG_HOME/t-rex or ~/.config/t-rex.
// Until t-rex's own folder exists, rex-dictate's older one is used if it
// is there; `setup` moves it.
func Dir() string {
	if d := os.Getenv("T_REX_CONFIG_DIR"); d != "" {
		return d
	}
	dir := configBase("t-rex")
	if _, err := os.Stat(dir); err != nil {
		if legacy := LegacyDir(); legacy != "" {
			if _, err := os.Stat(legacy); err == nil {
				return legacy
			}
		}
	}
	return dir
}

// LegacyDir is rex-dictate's config folder from before t-rex.
func LegacyDir() string {
	if os.Getenv("T_REX_CONFIG_DIR") != "" {
		return ""
	}
	return configBase("rex-dictate")
}

// NewDir is t-rex's own config folder, whether or not it exists yet.
func NewDir() string {
	if d := os.Getenv("T_REX_CONFIG_DIR"); d != "" {
		return d
	}
	return configBase("t-rex")
}

func configBase(name string) string {
	if runtime.GOOS == "windows" {
		if d, err := os.UserConfigDir(); err == nil {
			return filepath.Join(d, name)
		}
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, name)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", name)
}

// StateDir is where t-rex keeps marks, undo and history: on Windows
// %LocalAppData%\t-rex; elsewhere $XDG_STATE_HOME/t-rex or
// ~/.local/state/t-rex.
func StateDir() string { return StateDirFor("t-rex", "T_REX_STATE_DIR") }

// DictationStateDir is where rex-dictate keeps recordings and its history.
func DictationStateDir() string { return StateDirFor("rex-dictate", "REX_DICTATE_STATE_DIR") }

// StateDirFor is name's state folder, or the folder in env when it is set.
func StateDirFor(name, env string) string {
	if d := os.Getenv(env); d != "" {
		return d
	}
	if runtime.GOOS == "windows" {
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, name)
		}
	}
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, name)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", name)
}

func FilePath() string  { return filepath.Join(Dir(), "config.toml") }
func ModesDir() string  { return filepath.Join(Dir(), "modes") }
func StyleDir() string  { return filepath.Join(Dir(), "style") }
func StylePath() string { return filepath.Join(StyleDir(), "me.md") }

// extra holds defaults that other programs add, such as rex-dictate's.
var extra []string

// AddDefaults lays more defaults over t-rex's, for settings another program
// reads from the shared file.
func AddDefaults(toml string) { extra = append(extra, toml) }

// Defaults is every default in effect, t-rex's first.
func Defaults() []string { return append([]string{trex.Defaults}, extra...) }

func decodeDefaults(c *Config) error {
	for _, d := range Defaults() {
		if _, err := toml.Decode(d, c); err != nil {
			return fmt.Errorf("built-in defaults: %w", err)
		}
	}
	return nil
}

// Load reads the defaults and then the user's file, if there is one.
func Load() (*Config, error) { return LoadFile(FilePath()) }

func LoadFile(path string) (*Config, error) {
	var c Config
	if err := decodeDefaults(&c); err != nil {
		return nil, err
	}
	defaults := c.Providers
	c.Path = path
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &c, c.Validate()
	}
	if err != nil {
		return nil, err
	}
	// Decode the user's providers separately, so a provider the user only
	// partly sets keeps the rest of its defaults.
	var user struct {
		Providers map[string]Provider `toml:"providers"`
		Auto      struct {
			Rules []AutoRule `toml:"rules"`
		} `toml:"auto"`
	}
	md, err := toml.Decode(string(data), &user)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c.Auto.Rules = nil
	c.Providers = nil
	if _, err := toml.Decode(string(data), &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if !md.IsDefined("auto", "rules") {
		var d Config
		_ = decodeDefaults(&d)
		c.Auto.Rules = d.Auto.Rules
	}
	c.Providers = map[string]Provider{}
	for name, p := range defaults {
		c.Providers[name] = p
	}
	for name, p := range user.Providers {
		base, ok := defaults[name]
		if ok {
			p = mergeProvider(base, p, md, name)
		}
		c.Providers[name] = p
	}
	return &c, c.Validate()
}

// mergeProvider fills the fields the user's file leaves out from the default
// provider of the same name.
func mergeProvider(base, user Provider, md toml.MetaData, name string) Provider {
	set := func(key string) bool { return md.IsDefined("providers", name, key) }
	if !set("base_url") {
		user.BaseURL = base.BaseURL
	}
	if !set("api_key_env") {
		user.APIKeyEnv = base.APIKeyEnv
	}
	if !set("api_key_cmd") {
		user.APIKeyCmd = base.APIKeyCmd
	}
	if !set("stt_api") {
		user.STTAPI = base.STTAPI
	}
	if !set("stt_url") {
		user.STTURL = base.STTURL
	}
	if !set("managed") {
		user.Managed = base.Managed
	}
	if !set("headers") {
		user.Headers = base.Headers
	}
	return user
}

// Validate reports settings that cannot work.
func (c *Config) Validate() error {
	var problems []string
	if _, ok := c.Providers[c.Transcription.Provider]; c.Transcription.Provider != "" && !ok {
		problems = append(problems, fmt.Sprintf("transcription.provider %q is not a [providers.*] entry", c.Transcription.Provider))
	}
	if _, ok := c.Providers[c.LLM.Provider]; !ok {
		problems = append(problems, fmt.Sprintf("llm.provider %q is not a [providers.*] entry", c.LLM.Provider))
	}
	for name, p := range c.Providers {
		if p.STTAPI != "" && p.STTAPI != "openai" && p.STTAPI != "vercel" {
			problems = append(problems, fmt.Sprintf("providers.%s.stt_api must be \"openai\" or \"vercel\"", name))
		}
		if !p.Managed && p.BaseURL == "" {
			problems = append(problems, fmt.Sprintf("providers.%s needs base_url", name))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s: %s", c.Path, strings.Join(problems, "; "))
	}
	return nil
}

// Words is the vocabulary: the names and terms to spell the user's way.
func (c *Config) Words() []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range append(append([]string{}, c.Vocabulary...), c.Transcription.Vocabulary...) {
		if k := strings.ToLower(strings.TrimSpace(w)); k != "" && !seen[k] {
			seen[k] = true
			out = append(out, strings.TrimSpace(w))
		}
	}
	return out
}

// ProviderFor returns a provider with its base URL resolved: a managed local
// provider points at the [local] server.
func (c *Config) ProviderFor(name string) (Provider, error) {
	p, ok := c.Providers[name]
	if !ok {
		return Provider{}, fmt.Errorf("no provider named %q in %s", name, c.Path)
	}
	if p.Managed {
		p.BaseURL = c.LocalURL()
	}
	return p, nil
}

func (c *Config) LocalURL() string {
	host := c.Local.Host
	if host == "" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("http://%s:%d/v1", host, c.Local.Port)
}

// WriteDefault creates config.toml from the defaults unless it exists.
func WriteDefault() (string, bool, error) {
	path := FilePath()
	if _, err := os.Stat(path); err == nil {
		return path, false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return path, false, err
	}
	return path, true, os.WriteFile(path, []byte(trex.Starter), 0o644)
}

// The settings holding each program's default mode: dictation's, and
// t-rex's for rewriting what you typed. They differ because what you say and
// what you type at a prompt usually want different modes.
const (
	DictateKey = "default_mode"
	RewriteKey = "rewrite_mode"
)

// DefaultFor is the default mode the setting named key holds.
func (c *Config) DefaultFor(key string) string {
	if key == RewriteKey {
		return c.RewriteMode
	}
	return c.DefaultMode
}

// SetDefaultMode sets dictation's default mode.
func SetDefaultMode(mode string) error { return SetDefault(DictateKey, mode) }

// SetDefault rewrites the setting named key in config.toml, keeping the
// rest of the file and its comments as they are.
func SetDefault(key, mode string) error {
	if _, _, err := WriteDefault(); err != nil {
		return err
	}
	path := FilePath()
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	line := fmt.Sprintf("%s = %q", key, mode)
	text := string(data)
	re := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(key) + `\s*=.*$`)
	if re.MatchString(text) {
		text = re.ReplaceAllLiteralString(text, line)
	} else {
		text = line + "\n" + text
	}
	return os.WriteFile(path, []byte(text), 0o644)
}
