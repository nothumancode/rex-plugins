// Package author uses the stronger "style" model to write things for the
// user: their personal style profile, and new modes from a description.
package author

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/llm"
	"rex-plugins/t-rex/modes"
	"rex-plugins/t-rex/secret"
	"rex-plugins/t-rex/transform"
)

func SamplesDir() string { return filepath.Join(config.StyleDir(), "samples") }

func styleChat(ctx context.Context, c *config.Config, msgs []llm.Message) (string, error) {
	p, err := c.ProviderFor(c.LLM.Provider)
	if err != nil {
		return "", err
	}
	key, err := secret.Key(ctx, c.LLM.Provider, p)
	if err != nil {
		return "", err
	}
	model := c.LLM.StyleModel
	if model == "" {
		model = c.LLM.Model
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	return llm.Chat(ctx, p, key, msgs, llm.Options{Model: model, ReasoningEffort: c.LLM.StyleReasoningEffort})
}

var textExt = map[string]bool{".txt": true, ".md": true, ".markdown": true, ".eml": true, ".text": true, ".rst": true, ".org": true, ".html": true, ".htm": true, "": true}

// AddSamples copies writing samples into the style directory, skipping
// duplicates and files that are not text. Paths may be files, directories
// or glob patterns.
func AddSamples(paths []string, log func(string)) (int, error) {
	if err := os.MkdirAll(SamplesDir(), 0o700); err != nil {
		return 0, err
	}
	var files []string
	// One string may hold several paths, as typed in a single prompt.
	var split []string
	for _, p := range paths {
		if _, err := os.Stat(expandHome(p)); err != nil && strings.ContainsAny(p, " \t") {
			split = append(split, strings.Fields(p)...)
		} else {
			split = append(split, p)
		}
	}
	for _, p := range split {
		p = expandHome(p)
		matches, _ := filepath.Glob(p)
		if len(matches) == 0 {
			matches = []string{p}
		}
		for _, m := range matches {
			st, err := os.Stat(m)
			if err != nil {
				return 0, err
			}
			if !st.IsDir() {
				files = append(files, m)
				continue
			}
			_ = filepath.WalkDir(m, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if d.IsDir() && strings.HasPrefix(d.Name(), ".") && path != m {
					return filepath.SkipDir
				}
				if !d.IsDir() && textExt[strings.ToLower(filepath.Ext(path))] {
					files = append(files, path)
				}
				return nil
			})
		}
	}
	added := 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil || len(data) == 0 || !utf8.Valid(data) || len(data) > 2<<20 {
			log("skip  " + f + " (not a text file under 2 MB)")
			continue
		}
		sum := sha256.Sum256(data)
		name := hex.EncodeToString(sum[:6]) + "-" + sanitize(filepath.Base(f))
		dst := filepath.Join(SamplesDir(), name)
		if _, err := os.Stat(dst); err == nil {
			log("have  " + f)
			continue
		}
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			return added, err
		}
		log("add   " + f)
		added++
	}
	return added, nil
}

func sanitize(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r < 32 {
			return '_'
		}
		return r
	}, s)
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[2:])
	}
	return p
}

// corpus joins the samples, sharing a budget of characters between them so
// one long document does not crowd out the rest.
func corpus(budget int) (string, int, error) {
	entries, err := os.ReadDir(SamplesDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", 0, nil
		}
		return "", 0, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	var texts []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(SamplesDir(), e.Name()))
		if err == nil && len(strings.TrimSpace(string(data))) > 0 {
			texts = append(texts, strings.TrimSpace(string(data)))
		}
	}
	if len(texts) == 0 {
		return "", 0, nil
	}
	per := budget / len(texts)
	var b strings.Builder
	for i, t := range texts {
		if len(t) > per {
			cut := per
			for cut > 0 && !utf8.RuneStart(t[cut]) {
				cut--
			}
			t = t[:cut] + " […]"
		}
		fmt.Fprintf(&b, "<sample n=\"%d\">\n%s\n</sample>\n\n", i+1, t)
	}
	return b.String(), len(texts), nil
}

const learnPrompt = `You are an expert editor and linguist. Study the writing samples, all written by the same person, and write a style profile that lets another model write new text exactly as this person would.

The profile is given to a model that turns this person's voice dictation into written text. That model sees where the text is going (a chat message, an email, a commit message, a prompt to an AI coding agent, documentation, and so on), so describe how the person's style changes between those kinds of writing wherever the samples show it.

Cover, with concrete evidence from the samples:
1. Overall voice and tone, and the level of formality in each kind of writing.
2. Sentence and paragraph shape: length, rhythm, how they open and close.
3. Vocabulary: favourite words and phrases, jargon, British or American spelling, words they avoid.
4. Punctuation and typography: capitalisation, contractions, dashes, lists, emoji, exclamation marks.
5. Structure: greetings, sign-offs, headings, bullet use, how they make requests and give feedback.
6. How they write instructions or prompts for AI agents, if the samples include any.
7. A "Do" and "Don't" list of the most distinctive habits.
8. Two or three short before-and-after examples: a plain dictated sentence, rewritten in their voice.

Write the profile in Markdown, as direct instructions ("Write …", "Use …", "Never …"), under 900 words. Describe the style; do not copy private details such as names, addresses or numbers from the samples. Output only the profile.`

// Learn builds the style profile from every stored sample and saves it,
// keeping the previous profile as me.previous.md.
func Learn(ctx context.Context, c *config.Config) (string, int, error) {
	text, n, err := corpus(120000)
	if err != nil {
		return "", 0, err
	}
	if n == 0 {
		return "", 0, fmt.Errorf("no writing samples yet: add some with `rex-dictate me learn FILE…`")
	}
	out, err := styleChat(ctx, c, []llm.Message{
		{Role: "system", Content: learnPrompt},
		{Role: "user", Content: text},
	})
	if err != nil {
		return "", n, err
	}
	out = transform.Tidy(out)
	if out == "" {
		return "", n, errors.New("the model returned an empty profile")
	}
	path := config.StylePath()
	if old, err := os.ReadFile(path); err == nil {
		_ = os.WriteFile(filepath.Join(config.StyleDir(), "me.previous.md"), old, 0o600)
	}
	if err := os.WriteFile(path, []byte(out+"\n"), 0o600); err != nil {
		return "", n, err
	}
	return path, n, nil
}

const modePrompt = `You write modes for a voice dictation tool. A mode is a set of instructions for the model that turns a raw speech transcript into the text the user wants. The tool already removes filler words, applies self-corrections and spoken punctuation, and tells the model to output only the final text, so do not repeat those general rules.

Here is an example mode:

<example>
%s
</example>

Write the instructions for a new mode from the user's description. Use the same style as the example: one opening sentence that says what to produce, then 3 to 7 short, specific bullet points about content, structure, tone and format. Be faithful to the description and do not invent requirements it does not imply.

Reply in exactly this form:
title: <a short title, one to three words>
description: <one line, under 90 characters, saying what the mode does>
context: <screen if knowing what is on the target terminal's screen would help, otherwise none>
---
<the instructions>`

// NewMode writes a mode from a description of what it should do.
func NewMode(ctx context.Context, c *config.Config, name, description string) (modes.Mode, error) {
	example, _ := modes.Builtin("prompt")
	out, err := styleChat(ctx, c, []llm.Message{
		{Role: "system", Content: fmt.Sprintf(modePrompt, strings.TrimSpace(string(example.Render())))},
		{Role: "user", Content: "Mode name: " + name + "\nDescription: " + description},
	})
	if err != nil {
		return modes.Mode{}, err
	}
	out = transform.Tidy(out)
	head, body, ok := strings.Cut(out, "\n---\n")
	if !ok {
		head, body = "", out
	}
	m, err := modes.Parse(name, []byte("---\n"+head+"\n---\n"+body))
	if err != nil {
		m = modes.Mode{Name: name, Prompt: strings.TrimSpace(body), Context: "screen"}
	}
	if m.Description == "" {
		m.Description = description
	}
	if m.Title == "" {
		m.Title = name
	}
	m.Icon, m.Order = "star", 50
	return m, nil
}
