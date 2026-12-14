// Package desktop reads and edits freedesktop.org .desktop files while keeping
// comments, ordering and unknown keys intact.
package desktop

import (
	"bufio"
	"bytes"
	"strings"
)

// MainSection is the section every desktop entry must have.
const MainSection = "Desktop Entry"

type entry struct {
	key   string // empty for comments and blank lines
	value string
	raw   string
}

type section struct {
	name    string
	entries []entry
}

// File is a parsed .desktop file.
type File struct {
	preamble []string // lines before the first section header
	sections []*section
}

// Parse reads a .desktop file. It is lenient: malformed lines are kept as-is.
func Parse(b []byte) *File {
	f := &File{}
	var cur *section
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]"):
			cur = &section{name: trimmed[1 : len(trimmed)-1]}
			f.sections = append(f.sections, cur)
		case cur == nil:
			f.preamble = append(f.preamble, line)
		case trimmed == "" || strings.HasPrefix(trimmed, "#"):
			cur.entries = append(cur.entries, entry{raw: line})
		default:
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				cur.entries = append(cur.entries, entry{raw: line})
				continue
			}
			cur.entries = append(cur.entries, entry{key: strings.TrimSpace(k), value: strings.TrimSpace(v)})
		}
	}
	return f
}

// New returns an empty file with a [Desktop Entry] section.
func New() *File {
	return &File{sections: []*section{{name: MainSection}}}
}

func (f *File) section(name string, create bool) *section {
	for _, s := range f.sections {
		if s.name == name {
			return s
		}
	}
	if !create {
		return nil
	}
	s := &section{name: name}
	f.sections = append(f.sections, s)
	return s
}

// Sections lists section names in order.
func (f *File) Sections() []string {
	out := make([]string, 0, len(f.sections))
	for _, s := range f.sections {
		out = append(out, s.name)
	}
	return out
}

// Get returns the value of key in section, or "" when missing.
func (f *File) Get(sec, key string) string {
	s := f.section(sec, false)
	if s == nil {
		return ""
	}
	for _, e := range s.entries {
		if e.key == key {
			return e.value
		}
	}
	return ""
}

// Set replaces key's value in section, appending it when missing.
func (f *File) Set(sec, key, value string) {
	s := f.section(sec, true)
	for i, e := range s.entries {
		if e.key == key {
			s.entries[i].value = value
			return
		}
	}
	// Insert before trailing blank lines so sections stay visually grouped.
	at := len(s.entries)
	for at > 0 && s.entries[at-1].key == "" && strings.TrimSpace(s.entries[at-1].raw) == "" {
		at--
	}
	s.entries = append(s.entries[:at], append([]entry{{key: key, value: value}}, s.entries[at:]...)...)
}

// Delete removes key from section.
func (f *File) Delete(sec, key string) {
	s := f.section(sec, false)
	if s == nil {
		return
	}
	out := s.entries[:0]
	for _, e := range s.entries {
		if e.key != key {
			out = append(out, e)
		}
	}
	s.entries = out
}

// Bytes serialises the file.
func (f *File) Bytes() []byte {
	var b bytes.Buffer
	for _, l := range f.preamble {
		b.WriteString(l + "\n")
	}
	for i, s := range f.sections {
		if i > 0 || len(f.preamble) > 0 {
			if b.Len() > 0 && !bytes.HasSuffix(b.Bytes(), []byte("\n\n")) {
				b.WriteString("\n")
			}
		}
		b.WriteString("[" + s.name + "]\n")
		for _, e := range s.entries {
			if e.key == "" {
				b.WriteString(e.raw + "\n")
			} else {
				b.WriteString(e.key + "=" + e.value + "\n")
			}
		}
	}
	return b.Bytes()
}

// RewriteExec replaces the program in an Exec= value with program, keeping the
// arguments (such as %U) that follow it.
func RewriteExec(exec, program string) string {
	rest := ""
	s := strings.TrimSpace(exec)
	if strings.HasPrefix(s, `"`) {
		// Quoted program: find the closing unescaped quote.
		for i := 1; i < len(s); i++ {
			if s[i] == '\\' {
				i++
				continue
			}
			if s[i] == '"' {
				rest = s[i+1:]
				break
			}
		}
	} else if _, after, ok := strings.Cut(s, " "); ok {
		rest = " " + after
	}
	return QuoteArg(program) + strings.TrimRight(rest, " ")
}

// QuoteArg quotes a single Exec argument following the Desktop Entry spec.
// Backslashes are doubled twice: once for the quoting rules and once for the
// string-value escaping that is applied on top.
func QuoteArg(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n\"'\\><~|&;$*?#()`=%") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\\\`)
		case '"', '`', '$':
			b.WriteString(`\\`)
			b.WriteRune(r)
		case '%':
			b.WriteString("%%")
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
