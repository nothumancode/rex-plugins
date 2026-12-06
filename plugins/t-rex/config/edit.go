package config

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

// Set writes key = value into the [table] of config.toml (table "" is the
// top level), keeping the rest of the file and its comments. A commented
// line for the key, such as `# model = "gpt-6.2-sol"`, is replaced, so the
// setting stays where the file documents it. The file is checked after the
// change and left as it was if it no longer loads.
func Set(table, key, value string) error {
	return edit(func(text string) string { return SetIn(text, table, key, value) })
}

// Unset comments out key in [table], so the default applies again.
func Unset(table, key string) error {
	return edit(func(text string) string { return UnsetIn(text, table, key) })
}

// RemoveTable deletes [table] and the lines under it.
func RemoveTable(table string) error {
	return edit(func(text string) string { return RemoveTableIn(text, table) })
}

func edit(change func(string) string) error {
	if _, _, err := WriteDefault(); err != nil {
		return err
	}
	path := FilePath()
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(change(string(old))), 0o644); err != nil {
		return err
	}
	if _, err := LoadFile(path); err != nil {
		_ = os.WriteFile(path, old, 0o644)
		return fmt.Errorf("the change would break %s, so it was not made: %w", path, err)
	}
	return nil
}

// Quote is s as a TOML basic string.
func Quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

var header = regexp.MustCompile(`^\s*\[\s*([^\]]+?)\s*\]\s*(#.*)?$`)

// section is where [table]'s lines are: from just after its header (or the
// top of the file for "") to the next header. found is false when the file
// has no such table.
func section(lines []string, table string) (from, to int, found bool) {
	from = -1
	if table == "" {
		from, found = 0, true
	}
	for i, l := range lines {
		m := header.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		if from >= 0 {
			return from, i, true
		}
		if m[1] == table {
			from, found = i+1, true
		}
	}
	if from < 0 {
		return len(lines), len(lines), false
	}
	return from, len(lines), found
}

func keyLine(key string) *regexp.Regexp {
	return regexp.MustCompile(`^\s*` + regexp.QuoteMeta(key) + `\s*=`)
}

func commentedKey(key string) *regexp.Regexp {
	return regexp.MustCompile(`^\s*#\s*` + regexp.QuoteMeta(key) + `\s*=`)
}

// commentedHeader is a line such as "# [providers.mine]": an example of
// another table, which ends the run of lines that belong to this one.
var commentedHeader = regexp.MustCompile(`^\s*#\s*\[`)

// SetIn is Set on the text of a file.
func SetIn(text, table, key, value string) string {
	lines := strings.Split(text, "\n")
	line := key + " = " + value
	from, to, found := section(lines, table)
	if !found {
		text = strings.TrimRight(text, "\n")
		if text != "" {
			text += "\n\n"
		}
		return text + "[" + table + "]\n" + line + "\n"
	}
	set, commented := keyLine(key), commentedKey(key)
	for i := from; i < to; i++ {
		if set.MatchString(lines[i]) {
			lines[i] = line
			return strings.Join(lines, "\n")
		}
	}
	last := from - 1 // the last setting, commented or not, of this table
	for i := from; i < to; i++ {
		if commentedHeader.MatchString(lines[i]) {
			break
		}
		if commented.MatchString(lines[i]) {
			lines[i] = line
			return strings.Join(lines, "\n")
		}
		if t := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(lines[i]), "#")); strings.Contains(t, "=") && !header.MatchString(lines[i]) {
			last = i
		}
	}
	if table == "" && last < 0 {
		return line + "\n" + text
	}
	at := max(last+1, from)
	lines = append(lines[:at], append([]string{line}, lines[at:]...)...)
	return strings.Join(lines, "\n")
}

// UnsetIn is Unset on the text of a file.
func UnsetIn(text, table, key string) string {
	lines := strings.Split(text, "\n")
	from, to, found := section(lines, table)
	if !found {
		return text
	}
	set := keyLine(key)
	for i := from; i < to; i++ {
		if set.MatchString(lines[i]) {
			lines[i] = "# " + strings.TrimSpace(lines[i])
		}
	}
	return strings.Join(lines, "\n")
}

// RemoveTableIn is RemoveTable on the text of a file.
func RemoveTableIn(text, table string) string {
	lines := strings.Split(text, "\n")
	from, to, found := section(lines, table)
	if !found || table == "" {
		return text
	}
	start := from - 1
	// Comments just above the header go with it.
	for start > 0 && strings.HasPrefix(strings.TrimSpace(lines[start-1]), "#") && !commentedHeader.MatchString(lines[start-1]) {
		start--
	}
	out := append([]string{}, lines[:start]...)
	out = append(out, lines[to:]...)
	return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
}

// BuiltinProviders are the providers the defaults define.
func BuiltinProviders() map[string]bool {
	var c Config
	_ = decodeDefaults(&c)
	out := map[string]bool{}
	for name := range c.Providers {
		out[name] = true
	}
	return out
}

// HasTable reports whether config.toml has [table] itself.
func HasTable(table string) bool {
	data, err := os.ReadFile(FilePath())
	if err != nil {
		return false
	}
	_, _, found := section(strings.Split(string(data), "\n"), table)
	return found
}
