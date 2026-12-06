package pipeline

import (
	"testing"

	"rex-plugins/t-rex/modes"
)

func TestSpokenMode(t *testing.T) {
	set := []modes.Mode{
		{Name: "email", Title: "Email"},
		{Name: "command", Title: "Command"},
		{Name: "standup_notes", Title: "Standup"},
	}
	cases := []struct {
		in, mode, rest string
		ok             bool
	}{
		{"Email mode, tell Sam the demo moved.", "email", "tell Sam the demo moved.", true},
		{"switch to command mode: list files", "command", "list files", true},
		{"Okay, so email mode. Hi there", "email", "Hi there", true},
		{"standup notes mode yesterday I fixed it", "standup_notes", "yesterday I fixed it", true},
		{"The email mode is broken", "", "The email mode is broken", false},
		{"emails mode", "", "emails mode", false},
	}
	for _, c := range cases {
		mode, rest, ok := SpokenMode(c.in, set)
		if mode != c.mode || rest != c.rest || ok != c.ok {
			t.Errorf("SpokenMode(%q) = %q, %q, %v; want %q, %q, %v", c.in, mode, rest, ok, c.mode, c.rest, c.ok)
		}
	}
}

func TestSpokenSubmit(t *testing.T) {
	phrases := []string{"send it", "submit", "run it", "press enter"}
	cases := []struct {
		in, rest string
		ok       bool
	}{
		{"Run the tests, send it.", "Run the tests", true},
		{"list the go files and run it", "list the go files", true},
		{"fix the bug then press enter", "fix the bug", true},
		{"Send it.", "", true},
		{"make sure the form has a submit", "make sure the form has a submit", false},
		{"I want to send it to Sam tomorrow", "I want to send it to Sam tomorrow", false},
		{"add a button to submit", "add a button to submit", false},
	}
	for _, c := range cases {
		rest, ok := SpokenSubmit(c.in, phrases)
		if rest != c.rest || ok != c.ok {
			t.Errorf("SpokenSubmit(%q) = %q, %v; want %q, %v", c.in, rest, ok, c.rest, c.ok)
		}
	}
}
