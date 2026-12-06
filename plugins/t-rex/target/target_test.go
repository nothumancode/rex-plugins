package target

import (
	"strings"
	"testing"

	"rex-plugins/t-rex/config"
)

var auto = config.Auto{
	Fallback: "generic",
	Rules: []config.AutoRule{
		{Match: []string{"claude-code", "claude", "codex"}, Mode: "prompt"},
		{Match: []string{"zsh", "bash", "pwsh"}, Mode: "command"},
	},
}

func TestAutoMode(t *testing.T) {
	cases := []struct {
		name string
		info Info
		want string
	}{
		{"idle shell", Info{Process: "-zsh", Tree: []string{"-zsh"}}, "command"},
		{"agent behind a wrapper", Info{Process: "fnox", Tree: []string{"fnox", "claude"}}, "prompt"},
		{"program status wins", Info{Apps: []string{"claude-code"}, Process: "node", Tree: []string{"node"}}, "prompt"},
		{"agent started from a shell", Info{Process: "zsh", Tree: []string{"zsh", "codex"}}, "prompt"},
		{"editor", Info{Process: "nvim", Tree: []string{"nvim"}}, "generic"},
		{"windows shell", Info{Process: "pwsh.exe", Tree: []string{"pwsh.exe"}}, "command"},
		{"windows agent", Info{Process: "node.exe", Tree: []string{"node.exe"}, Apps: []string{"codex"}}, "prompt"},
		{"nothing known", Info{}, "generic"},
	}
	for _, c := range cases {
		if got, _ := AutoMode(c.info, auto); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestDescribeAndContext(t *testing.T) {
	i := Info{Block: "b", Process: "fnox", Tree: []string{"fnox", "claude"}, Cwd: "/tmp/x", Shell: "-zsh", Screen: "line1\nline2"}
	if d := i.Describe(); d != "fnox in /tmp/x" {
		t.Errorf("describe: %q", d)
	}
	ctx := i.ForModel(true)
	for _, want := range []string{"fnox > claude", "Shell: zsh", "/tmp/x", "line2"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("context lacks %q:\n%s", want, ctx)
		}
	}
	if strings.Contains(i.ForModel(false), "line2") {
		t.Error("screen sent when not asked for")
	}
	for cwd, want := range map[string]string{`C:\\Users\\t`: "Windows", "/home/t": "Linux", "/Users/t": "macOS", "/tmp": ""} {
		if got := guessOS(Info{Cwd: cwd}); got != want {
			t.Errorf("guessOS(%s) = %q, want %q", cwd, got, want)
		}
	}
	if got := lastLines("a\nb\nc\n\n", 2); got != "b\nc" {
		t.Errorf("lastLines: %q", got)
	}
}
