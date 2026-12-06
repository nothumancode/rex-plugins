package modes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltins(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range s.List() {
		names = append(names, m.Name)
		if m.Prompt == "" || m.Title == "" || m.Description == "" {
			t.Errorf("mode %s is incomplete: %+v", m.Name, m)
		}
	}
	if got := strings.Join(names, ","); got != "generic,command,prompt,email,me,sql" {
		t.Fatalf("built-in order: %s", got)
	}
	if me, _ := s.Get("me"); !strings.Contains(me.Prompt, "{{style}}") {
		t.Fatal("me mode must include the style placeholder")
	}
}

func TestParseRenderRoundTrip(t *testing.T) {
	src := "---\ntitle: Stand-up\ndescription: \"Yesterday, today, blockers\" \norder: 7\ncontext: none\nsubmit: true\nmodel: gpt-x # cheaper\n---\nDo the thing.\n"
	m, err := Parse("standup", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "Stand-up" || m.Description != "Yesterday, today, blockers" || m.Order != 7 || m.Context != "none" || !m.Submit || m.Model != "gpt-x" || m.Prompt != "Do the thing." {
		t.Fatalf("parsed: %+v", m)
	}
	again, err := Parse("standup", m.Render())
	if err != nil || again.Title != m.Title || again.Prompt != m.Prompt || again.Submit != m.Submit {
		t.Fatalf("round trip: %+v %v", again, err)
	}
	if _, err := Parse("x", []byte("---\ncontext: maybe\n---\n")); err == nil {
		t.Fatal("bad context should fail")
	}
}

func TestOverrideHideReset(t *testing.T) {
	dir := t.TempDir()
	s, _ := Load(dir)
	path, err := s.Materialize("email")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(path, []byte("---\ntitle: Mail\n---\nShort emails.\n"), 0o644)
	s, _ = Load(dir)
	m, _ := s.Get("email")
	if m.Title != "Mail" || !m.Builtin || !m.Custom {
		t.Fatalf("override not used: %+v", m)
	}
	if err := s.Delete("email"); err != nil {
		t.Fatal(err)
	}
	s, _ = Load(dir)
	if _, ok := s.Get("email"); ok {
		t.Fatal("deleted built-in should be hidden")
	}
	if err := s.Reset("email"); err != nil {
		t.Fatal(err)
	}
	s, _ = Load(dir)
	if m, ok := s.Get("email"); !ok || m.Title != "Email" {
		t.Fatalf("reset: %+v %v", m, ok)
	}
	if _, err := os.Stat(filepath.Join(dir, "email.md")); !os.IsNotExist(err) {
		t.Fatal("reset should remove the user's file")
	}
}

func TestUserModesAndRename(t *testing.T) {
	dir := t.TempDir()
	s, _ := Load(dir)
	if _, err := s.Save(Mode{Name: "slack", Title: "Slack", Context: "none", Order: 50, Prompt: "Casual."}); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename("slack", "chat"); err != nil {
		t.Fatal(err)
	}
	s, _ = Load(dir)
	if _, ok := s.Get("slack"); ok {
		t.Fatal("old name remains")
	}
	if m, ok := s.Get("chat"); !ok || m.Builtin || m.Prompt != "Casual." {
		t.Fatalf("renamed: %+v %v", m, ok)
	}
	if err := s.Rename("email", "mail"); err == nil {
		t.Fatal("built-ins cannot be renamed")
	}
	if err := s.Delete("chat"); err != nil {
		t.Fatal(err)
	}
	s, _ = Load(dir)
	if _, ok := s.Get("chat"); ok {
		t.Fatal("deleted user mode remains")
	}
}

func TestValidName(t *testing.T) {
	for _, ok := range []string{"slack", "standup_notes", "a1"} {
		if ValidName(ok) != nil {
			t.Errorf("%s should be valid", ok)
		}
	}
	for _, bad := range []string{"auto", "Slack", "1x", "with-dash", "", strings.Repeat("a", 40)} {
		if ValidName(bad) == nil {
			t.Errorf("%q should be invalid", bad)
		}
	}
}
