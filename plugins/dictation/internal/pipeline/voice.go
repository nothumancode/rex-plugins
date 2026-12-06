package pipeline

import (
	"regexp"
	"strings"

	"rex-plugins/t-rex/modes"
)

// SpokenMode finds a mode named at the start of the transcript, as in
// "email mode, tell Sam the demo moved" or "switch to command mode: list
// files". It returns the mode and the rest of the transcript.
func SpokenMode(text string, set []modes.Mode) (string, string, bool) {
	for _, m := range set {
		names := []string{regexp.QuoteMeta(m.Name)}
		if t := strings.ToLower(m.Title); t != m.Name {
			names = append(names, regexp.QuoteMeta(t))
		}
		if strings.Contains(m.Name, "_") {
			names = append(names, regexp.QuoteMeta(strings.ReplaceAll(m.Name, "_", " ")))
		}
		re := regexp.MustCompile(`(?i)^\s*(?:(?:ok(?:ay)?|so|um|uh|right|alright)[\s,.]+)*(?:(?:switch|change)\s+to\s+(?:the\s+)?|use\s+(?:the\s+)?)?(?:` +
			strings.Join(names, "|") + `)\s+mode\b[\s,.:;!?-]*`)
		if loc := re.FindStringIndex(text); loc != nil {
			return m.Name, strings.TrimSpace(text[loc[1]:]), true
		}
	}
	return "", text, false
}

// SpokenSubmit finds a submit phrase at the very end of the transcript, as in
// "run the tests, send it." It returns the transcript without it.
func SpokenSubmit(text string, phrases []string) (string, bool) {
	if len(phrases) == 0 {
		return text, false
	}
	var alts []string
	for _, p := range phrases {
		if p = strings.TrimSpace(p); p != "" {
			alts = append(alts, strings.ReplaceAll(regexp.QuoteMeta(p), `\ `, `\s+`))
		}
	}
	if len(alts) == 0 {
		return text, false
	}
	// The phrase must stand apart: start of text, or after punctuation or
	// "and"/"then", so "make sure to submit" in the middle is left alone.
	re := regexp.MustCompile(`(?i)(?:^|[,.;:!?—-]\s*|\s+(?:and|then|and\s+then)\s+)(?:` +
		strings.Join(alts, "|") + `)[\s.!]*$`)
	loc := re.FindStringIndex(text)
	if loc == nil {
		return text, false
	}
	return strings.TrimSpace(strings.TrimRight(strings.TrimSpace(text[:loc[0]]), ",;:—-")), true
}
