package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"golang.org/x/term"

	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/llm"
	"rex-plugins/t-rex/secret"
)

const providersUsage = `usage: PROG providers [COMMAND]

The model that rewrites text, and the OpenAI-compatible providers it can
use. Keys you enter here are saved in the system keychain, apart from fnox
and your environment, and are used before them.

  list [--json]                     The model, the providers and where each key comes from
  use NAME [MODEL]                  Rewrite with provider NAME (and MODEL)
  model MODEL                       Rewrite with MODEL, from the current provider
  effort LEVEL                      Reasoning effort: none, minimal, low, medium, high, or default
  add NAME URL                      Add a provider, or change its base URL
  key NAME [--stdin]                Save its API key: asked for without showing it, or read from stdin
  forget NAME                       Remove the saved key (fnox and the environment are not touched)
  rm NAME                           Remove a provider you added, and its saved key
  test [NAME] [--model MODEL]       Send the model a one-word request to check the key and model

Every command takes --json, which prints {"ok":true,...} for the Rex actions.
`

// ProviderInfo is one provider, as providers list --json shows it.
type ProviderInfo struct {
	Name       string `json:"name"`
	BaseURL    string `json:"base_url"`
	Key        string `json:"key"` // saved, config, $NAME, command, or "" for none
	KeyLabel   string `json:"key_label"`
	KeyCommand string `json:"key_command,omitempty"`
	KeyEnv     string `json:"key_env,omitempty"`
	Builtin    bool   `json:"builtin"`
	Custom     bool   `json:"custom"` // config.toml has a [providers.NAME] of its own
	Rewrites   bool   `json:"rewrites"`
	Managed    bool   `json:"managed,omitempty"`
}

var providerName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Providers runs the providers command.
func Providers(args []string) int {
	sub := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("providers "+sub, flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	stdin := fs.Bool("stdin", false, "read the key from stdin")
	model := fs.String("model", "", "the model to test")
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage(providersUsage)) }
	pos, err := Parse(fs, args)
	if err != nil {
		return 2
	}
	cfg, err := config.Load()
	if err != nil {
		return Fail("%v", err)
	}
	done := func(format string, a ...any) int {
		msg := fmt.Sprintf(format, a...)
		if *asJSON {
			out, _ := json.Marshal(map[string]any{"ok": true, "message": msg})
			fmt.Println(string(out))
		} else {
			fmt.Println(msg)
		}
		return 0
	}
	fail := func(format string, a ...any) int {
		if *asJSON {
			out, _ := json.Marshal(map[string]any{"ok": false, "error": fmt.Sprintf(format, a...)})
			fmt.Println(string(out))
			return 1
		}
		return Fail(format, a...)
	}
	need := func(n int, what string) bool {
		if len(pos) < n {
			fmt.Fprintf(os.Stderr, "usage: %s providers %s %s\n", Prog, sub, what)
			return false
		}
		return true
	}
	known := func(name string) bool {
		_, ok := cfg.Providers[name]
		return ok
	}

	switch sub {
	case "list", "ls":
		return listProviders(cfg, *asJSON)

	case "use":
		if !need(1, "NAME [MODEL]") {
			return 2
		}
		if !known(pos[0]) {
			return fail("no provider named %q: add it with `%s providers add %s URL`", pos[0], Prog, pos[0])
		}
		if err := config.Set("llm", "provider", config.Quote(pos[0])); err != nil {
			return fail("%v", err)
		}
		m := cfg.LLM.Model
		if len(pos) > 1 && pos[1] != "" {
			m = pos[1]
			if err := config.Set("llm", "model", config.Quote(m)); err != nil {
				return fail("%v", err)
			}
		}
		return done("rewriting with %s via %s", m, pos[0])

	case "model":
		if !need(1, "MODEL") {
			return 2
		}
		if strings.TrimSpace(pos[0]) == "" {
			return fail("the model name is empty")
		}
		if err := config.Set("llm", "model", config.Quote(strings.TrimSpace(pos[0]))); err != nil {
			return fail("%v", err)
		}
		return done("rewriting with %s via %s", strings.TrimSpace(pos[0]), cfg.LLM.Provider)

	case "effort":
		if !need(1, "none|minimal|low|medium|high|default") {
			return 2
		}
		level := strings.ToLower(pos[0])
		switch level {
		case "default":
			if err := config.Unset("llm", "reasoning_effort"); err != nil {
				return fail("%v", err)
			}
			return done("reasoning effort: the default")
		case "none", "minimal", "low", "medium", "high", "xhigh":
			if err := config.Set("llm", "reasoning_effort", config.Quote(level)); err != nil {
				return fail("%v", err)
			}
			return done("reasoning effort: %s", level)
		}
		return fail("%q is not a reasoning effort: none, minimal, low, medium, high or default", pos[0])

	case "add", "url":
		if !need(2, "NAME URL") {
			return 2
		}
		name, url := pos[0], strings.TrimRight(strings.TrimSpace(pos[1]), "/")
		if !providerName.MatchString(name) {
			return fail("a provider's name is lowercase letters, digits, - and _, such as groq")
		}
		if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
			return fail("the base URL starts with https://, such as https://api.groq.com/openai/v1")
		}
		if err := config.Set("providers."+name, "base_url", config.Quote(url)); err != nil {
			return fail("%v", err)
		}
		if known(name) {
			return done("%s now uses %s", name, url)
		}
		return done("added %s at %s; save its key with `%s providers key %s`", name, url, Prog, name)

	case "key":
		if !need(1, "NAME") {
			return 2
		}
		name := pos[0]
		if !known(name) {
			return fail("no provider named %q", name)
		}
		key, err := readKey(name, *stdin)
		if err != nil {
			return fail("%v", err)
		}
		if err := secret.Save(name, key); err != nil {
			return fail("%v", err)
		}
		return done("saved the %s key in %s; T-Rex uses it before the environment and fnox", name, secret.Where())

	case "forget":
		if !need(1, "NAME") {
			return 2
		}
		if _, ok := secret.Saved(pos[0]); !ok {
			return done("no key saved for %s", pos[0])
		}
		if err := secret.Forget(pos[0]); err != nil {
			return fail("%v", err)
		}
		return done("removed the saved %s key", pos[0])

	case "rm", "remove":
		if !need(1, "NAME") {
			return 2
		}
		name := pos[0]
		if name == cfg.LLM.Provider || name == cfg.Transcription.Provider {
			return fail("%s is in use: choose another provider first", name)
		}
		if config.BuiltinProviders()[name] {
			if config.HasTable("providers." + name) {
				if err := config.RemoveTable("providers." + name); err != nil {
					return fail("%v", err)
				}
				return done("%s is back to its built-in settings", name)
			}
			return fail("%s is built in, so it can't be removed", name)
		}
		if !config.HasTable("providers." + name) {
			return fail("no provider named %q in %s", name, cfg.Path)
		}
		if err := config.RemoveTable("providers." + name); err != nil {
			return fail("%v", err)
		}
		_ = secret.Forget(name)
		return done("removed %s", name)

	case "test":
		name := cfg.LLM.Provider
		if len(pos) > 0 {
			name = pos[0]
		}
		m := cfg.LLM.Model
		if *model != "" {
			m = *model
		}
		p, err := cfg.ProviderFor(name)
		if err != nil {
			return fail("%v", err)
		}
		// Within a Rex action's 30 seconds.
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		key, err := secret.Key(ctx, name, p)
		if err != nil {
			return fail("%v", err)
		}
		start := time.Now()
		out, err := llm.Chat(ctx, p, key, []llm.Message{
			{Role: "system", Content: "Reply with the single word OK."},
			{Role: "user", Content: "ping"},
		}, llm.Options{Model: m, ReasoningEffort: cfg.LLM.ReasoningEffort})
		if err != nil {
			return fail("%s via %s: %v", m, name, err)
		}
		return done("%s via %s answered %q in %.1f s", m, name, strings.TrimSpace(out), time.Since(start).Seconds())
	}
	fmt.Fprint(os.Stderr, usage(providersUsage))
	return 2
}

func listProviders(cfg *config.Config, asJSON bool) int {
	builtin := config.BuiltinProviders()
	var names []string
	for name := range cfg.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	var list []ProviderInfo
	for _, name := range names {
		p := cfg.Providers[name]
		src := secret.Source(name, p)
		list = append(list, ProviderInfo{
			Name: name, BaseURL: p.BaseURL, Key: src, KeyLabel: secret.Label(src, p),
			KeyCommand: strings.Join(p.APIKeyCmd, " "), KeyEnv: p.APIKeyEnv,
			Builtin: builtin[name], Custom: config.HasTable("providers." + name),
			Rewrites: name == cfg.LLM.Provider, Managed: p.Managed,
		})
	}
	if asJSON {
		out, _ := json.Marshal(map[string]any{
			"ok": true,
			"llm": map[string]string{
				"provider": cfg.LLM.Provider, "model": cfg.LLM.Model, "reasoning_effort": cfg.LLM.ReasoningEffort,
			},
			"providers": list,
			"key_store": secret.Where(),
		})
		fmt.Println(string(out))
		return 0
	}
	effort := cfg.LLM.ReasoningEffort
	if effort == "" {
		effort = "none set"
	}
	fmt.Printf("Rewriting with %s via %s (reasoning effort: %s)\n\n", cfg.LLM.Model, cfg.LLM.Provider, effort)
	for _, p := range list {
		mark := "  "
		if p.Rewrites {
			mark = "* "
		}
		fmt.Printf("%s%-12s %-45s key %s\n", mark, p.Name, p.BaseURL, p.KeyLabel)
	}
	fmt.Printf("\nKeys you save go in %s.\n", secret.Where())
	return 0
}

// readKey asks for the key without showing it, or reads it from stdin.
func readKey(name string, fromStdin bool) (string, error) {
	fd := int(os.Stdin.Fd())
	if fromStdin || !term.IsTerminal(fd) {
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 64<<10))
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(data)), nil
	}
	fmt.Printf("API key for %s (it won't show as you type; Return when done): ", name)
	b, err := term.ReadPassword(fd)
	fmt.Println()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(b)) == "" {
		return "", errors.New("no key entered: nothing saved")
	}
	return strings.TrimSpace(string(b)), nil
}
