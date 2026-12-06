// Package modes loads dictation modes: built-in Markdown files shipped in
// the binary, overridden or added to by files in the user's modes directory.
//
// A mode file is Markdown with a small front matter:
//
//	---
//	title: Email
//	description: Turn speech into a ready-to-send email
//	icon: person
//	order: 4
//	context: none        # screen (default) or none
//	submit: false        # press Enter after inserting
//	raw: false           # skip the cleanup model
//	model: gpt-5.4-mini  # cleanup model for this mode only
//	hidden: false        # hide a built-in mode
//	---
//	Instructions for the cleanup model.
package modes

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	trex "rex-plugins/t-rex"
)

type Mode struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Order       int    `json:"order"`
	Context     string `json:"context"`
	Submit      bool   `json:"submit,omitempty"`
	Raw         bool   `json:"raw,omitempty"`
	Model       string `json:"model,omitempty"`
	Hidden      bool   `json:"hidden,omitempty"`
	// Preview, when set, says whether t-rex shows the result before it
	// replaces your text, whatever the config's preview says.
	Preview *bool  `json:"preview,omitempty"`
	Prompt  string `json:"-"`

	Builtin bool   `json:"builtin"`
	Custom  bool   `json:"custom"` // a user file exists for it
	Path    string `json:"path,omitempty"`
}

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// ValidName reports whether name can be a mode: lowercase letters, digits
// and underscores, as Rex action names need.
func ValidName(name string) error {
	if name == "auto" {
		return errors.New(`"auto" is reserved for choosing a mode from the target`)
	}
	if !nameRE.MatchString(name) {
		return fmt.Errorf("mode name %q must be lowercase letters, digits and underscores, starting with a letter", name)
	}
	return nil
}

// Parse reads a mode file.
func Parse(name string, data []byte) (Mode, error) {
	m := Mode{Name: name, Context: "screen", Order: 100}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if strings.HasPrefix(text, "---\n") {
		end := strings.Index(text[4:], "\n---")
		if end < 0 {
			return m, fmt.Errorf("mode %s: front matter is not closed with ---", name)
		}
		front := text[4 : 4+end]
		text = strings.TrimPrefix(text[4+end+4:], "\n")
		sc := bufio.NewScanner(strings.NewReader(front))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				return m, fmt.Errorf("mode %s: front matter line %q is not key: value", name, line)
			}
			k = strings.TrimSpace(k)
			v = unquote(stripComment(strings.TrimSpace(v)))
			switch k {
			case "title":
				m.Title = v
			case "description":
				m.Description = v
			case "icon":
				m.Icon = v
			case "order":
				n, err := strconv.Atoi(v)
				if err != nil {
					return m, fmt.Errorf("mode %s: order: %v", name, err)
				}
				m.Order = n
			case "context":
				if v != "screen" && v != "none" {
					return m, fmt.Errorf("mode %s: context must be screen or none", name)
				}
				m.Context = v
			case "submit":
				m.Submit = v == "true"
			case "raw":
				m.Raw = v == "true"
			case "model":
				m.Model = v
			case "hidden":
				m.Hidden = v == "true"
			case "preview":
				b := v == "true"
				m.Preview = &b
			}
		}
	}
	m.Prompt = strings.TrimSpace(text)
	if m.Title == "" {
		m.Title = strings.ToUpper(name[:1]) + strings.ReplaceAll(name[1:], "_", " ")
	}
	return m, nil
}

func stripComment(v string) string {
	if strings.HasPrefix(v, `"`) {
		return v
	}
	if i := strings.Index(v, " #"); i >= 0 {
		return strings.TrimSpace(v[:i])
	}
	return v
}

func unquote(v string) string {
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		if s, err := strconv.Unquote(v); err == nil {
			return s
		}
	}
	return v
}

// Render writes a mode back out as a mode file.
func (m Mode) Render() []byte {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "title: %s\n", m.Title)
	if m.Description != "" {
		fmt.Fprintf(&b, "description: %s\n", m.Description)
	}
	if m.Icon != "" {
		fmt.Fprintf(&b, "icon: %s\n", m.Icon)
	}
	fmt.Fprintf(&b, "order: %d\n", m.Order)
	fmt.Fprintf(&b, "context: %s\n", m.Context)
	if m.Submit {
		b.WriteString("submit: true\n")
	}
	if m.Raw {
		b.WriteString("raw: true\n")
	}
	if m.Model != "" {
		fmt.Fprintf(&b, "model: %s\n", m.Model)
	}
	if m.Hidden {
		b.WriteString("hidden: true\n")
	}
	if m.Preview != nil {
		fmt.Fprintf(&b, "preview: %t\n", *m.Preview)
	}
	b.WriteString("---\n")
	b.WriteString(m.Prompt)
	b.WriteString("\n")
	return []byte(b.String())
}

// Set is every mode, built-in and the user's, in display order.
type Set struct {
	Dir   string
	modes map[string]Mode
}

// Load reads the built-in modes and those in dir. A user file with a
// built-in's name replaces it.
func Load(dir string) (*Set, error) {
	s := &Set{Dir: dir, modes: map[string]Mode{}}
	entries, err := fs.ReadDir(trex.Modes, "builtin")
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".md")
		if ValidName(name) != nil {
			continue
		}
		data, err := fs.ReadFile(trex.Modes, "builtin/"+e.Name())
		if err != nil {
			return nil, err
		}
		m, err := Parse(name, data)
		if err != nil {
			return nil, err
		}
		m.Builtin = true
		s.modes[name] = m
	}
	files, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var problems []string
	for _, f := range files {
		// Hidden files are an editor's or a file system's, such as ._x.md.
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".md") || strings.HasPrefix(f.Name(), ".") {
			continue
		}
		name := strings.TrimSuffix(f.Name(), ".md")
		if ValidName(name) != nil {
			problems = append(problems, fmt.Sprintf("%s: bad mode name", f.Name()))
			continue
		}
		path := filepath.Join(dir, f.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		m, err := Parse(name, data)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		_, m.Builtin = s.modes[name]
		m.Custom, m.Path = true, path
		s.modes[name] = m
	}
	if len(problems) > 0 {
		return s, fmt.Errorf("some modes were skipped: %s", strings.Join(problems, "; "))
	}
	return s, nil
}

// List returns the visible modes, by order and then name.
func (s *Set) List() []Mode {
	var out []Mode
	for _, m := range s.modes {
		if !m.Hidden {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Get finds a visible mode by name.
func (s *Set) Get(name string) (Mode, bool) {
	m, ok := s.modes[name]
	if !ok || m.Hidden {
		return Mode{}, false
	}
	return m, true
}

// Builtin returns the shipped version of a built-in mode.
func Builtin(name string) (Mode, bool) {
	data, err := fs.ReadFile(trex.Modes, "builtin/"+name+".md")
	if err != nil {
		return Mode{}, false
	}
	m, err := Parse(name, data)
	if err != nil {
		return Mode{}, false
	}
	m.Builtin = true
	return m, true
}

// PathFor is where a user file for the mode lives.
func (s *Set) PathFor(name string) string { return filepath.Join(s.Dir, name+".md") }

// Save writes the mode to the user's directory.
func (s *Set) Save(m Mode) (string, error) {
	if err := ValidName(m.Name); err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return "", err
	}
	path := s.PathFor(m.Name)
	if err := os.WriteFile(path, m.Render(), 0o644); err != nil {
		return "", err
	}
	_, builtin := Builtin(m.Name)
	m.Builtin, m.Custom, m.Path = builtin, true, path
	s.modes[m.Name] = m
	return path, nil
}

// Materialize makes sure the mode has a user file, copying a built-in, so
// it can be edited. It returns the file's path.
func (s *Set) Materialize(name string) (string, error) {
	m, ok := s.modes[name]
	if !ok {
		return "", fmt.Errorf("no mode named %q", name)
	}
	if m.Custom {
		return m.Path, nil
	}
	m.Hidden = false
	return s.Save(m)
}

// Delete removes a user mode. A built-in mode is hidden instead, and Reset
// brings it back.
func (s *Set) Delete(name string) error {
	m, ok := s.modes[name]
	if !ok {
		return fmt.Errorf("no mode named %q", name)
	}
	if m.Builtin {
		m.Hidden = true
		_, err := s.Save(m)
		return err
	}
	if err := os.Remove(m.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	delete(s.modes, name)
	return nil
}

// Reset removes the user's file for a built-in mode, restoring it.
func (s *Set) Reset(name string) error {
	b, ok := Builtin(name)
	if !ok {
		return fmt.Errorf("%q is not a built-in mode", name)
	}
	if err := os.Remove(s.PathFor(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s.modes[name] = b
	return nil
}

// Rename gives a user mode a new name.
func (s *Set) Rename(old, name string) error {
	if err := ValidName(name); err != nil {
		return err
	}
	m, ok := s.modes[old]
	if !ok {
		return fmt.Errorf("no mode named %q", old)
	}
	if _, taken := s.modes[name]; taken {
		return fmt.Errorf("a mode named %q already exists", name)
	}
	if m.Builtin {
		return fmt.Errorf("%q is built in; copy it with `modes new %s --from %s` instead", old, name, old)
	}
	m.Name = name
	if _, err := s.Save(m); err != nil {
		return err
	}
	delete(s.modes, old)
	return os.Remove(s.PathFor(old))
}
