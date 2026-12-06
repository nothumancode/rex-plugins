package transform

import (
	"path/filepath"
	"strings"
	"testing"

	"rex-plugins/t-rex/modes"
	"rex-plugins/t-rex/target"
)

func TestTidy(t *testing.T) {
	cases := map[string]string{
		"```bash\nls -la\n```":       "ls -la",
		"  plain  ":                  "plain",
		"<output>text</output>":      "text",
		"a ``` b":                    "a ``` b",
		"```\nline 1\nline 2\n```\n": "line 1\nline 2",
	}
	for in, want := range cases {
		if got := Tidy(in); got != want {
			t.Errorf("Tidy(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMessages(t *testing.T) {
	t.Setenv("T_REX_CONFIG_DIR", t.TempDir())
	set, _ := modes.Load(filepath.Join(t.TempDir(), "modes"))
	me, _ := set.Get("me")
	info := target.Info{Block: "b", Process: "zsh", Tree: []string{"zsh"}, Screen: "SCREEN"}
	msgs := Messages(me, info, "hello", true, []string{"Tomas"}, Speech)
	if len(msgs) != 2 || !strings.Contains(msgs[0].Content, "No profile has been learned") || strings.Contains(msgs[0].Content, "{{style}}") {
		t.Fatalf("system: %s", msgs[0].Content)
	}
	for _, want := range []string{"<transcript>\nhello\n</transcript>", "SCREEN", "Preferred spellings of names and terms: Tomas"} {
		if !strings.Contains(msgs[1].Content, want) {
			t.Errorf("user message lacks %q:\n%s", want, msgs[1].Content)
		}
	}
	email, _ := set.Get("email") // context: none
	if strings.Contains(Messages(email, info, "hi", true, nil, Typed)[1].Content, "SCREEN") {
		t.Error("email mode should not see the screen")
	}
}

func TestTypedText(t *testing.T) {
	t.Setenv("T_REX_CONFIG_DIR", t.TempDir())
	set, _ := modes.Load(filepath.Join(t.TempDir(), "modes"))
	cmd, _ := set.Get("command")
	msgs := Messages(cmd, target.Info{}, "list go files", false, nil, Typed)
	if !strings.Contains(msgs[0].Content, "just typed") || strings.Contains(msgs[0].Content, "disfluencies") {
		t.Fatalf("typed text got the speech rules: %s", msgs[0].Content[:300])
	}
	if !strings.HasSuffix(msgs[1].Content, "<text>\nlist go files\n</text>") {
		t.Fatalf("user message: %q", msgs[1].Content)
	}
}
