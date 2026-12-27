package exporting

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Part carries either literal text (including path separators) or one key ID.
type Part struct {
	Text string `json:"text,omitempty"`
	Key  string `json:"key,omitempty"`
}

type Problem struct {
	Segment int    `json:"segment"`
	Code    string `json:"code"`
}

type Problems []Problem

func (p Problems) Error() string { return "invalid export template" }

type template [][]Part

func compile(parts []Part, keys []Key, customReason *string) (template, error) {
	known := make(map[string]bool, len(keys))
	for _, k := range keys {
		known[k.ID] = true
	}
	var issues Problems
	result := template{nil}
	add := func(code string) { issues = append(issues, Problem{len(result) - 1, code}) }
	var sample strings.Builder
	// A marker keeps unknown values distinct from empty segments. Values are
	// sanitized later, without ever treating them as template syntax.
	finish := func(last bool) {
		s := sample.String()
		sample.Reset()
		if len(result) == 1 {
			if s == "" && !last || len(s) >= 2 && s[1] == ':' && asciiLetter(s[0]) {
				add("absolute")
			}
			if last && strings.TrimSpace(s) == "" {
				add("empty")
			}
		}
		switch {
		case strings.TrimSpace(s) == "":
			if last {
				add("missingFilename")
			} else {
				add("emptyDirectory")
			}
		case s == "." || s == "..":
			add("dotSegment")
		default:
			if reserved(s) {
				add("reserved")
			}
			if !last && strings.TrimRight(s, ". ") != s {
				add("trailingDotOrSpace")
			}
		}
	}
	appendPart := func(p Part) {
		i := len(result) - 1
		result[i] = append(result[i], p)
	}
	for _, p := range parts {
		if (p.Text == "") == (p.Key == "") {
			add("invalidPart")
			continue
		}
		if p.Key != "" {
			if !known[p.Key] {
				if customReason != nil && strings.HasPrefix(p.Key, customPrefix) {
					add(*customReason)
				} else {
					add("unknownKey")
				}
			}
			sample.WriteByte('#')
			appendPart(p)
			continue
		}
		text := strings.ReplaceAll(p.Text, "\\", "/")
		for {
			chunk, rest, split := strings.Cut(text, "/")
			if chunk != "" {
				if strings.ContainsAny(chunk, `:*?"<>|`) || strings.IndexFunc(chunk, unicode.IsControl) >= 0 {
					add("illegalCharacter")
				}
				appendPart(Part{Text: chunk})
				sample.WriteString(chunk)
			}
			if !split {
				break
			}
			finish(false)
			result = append(result, nil)
			text = rest
		}
	}
	finish(true)
	if len(issues) != 0 {
		return nil, issues
	}
	return result, nil
}

func asciiLetter(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }

func reserved(s string) bool {
	first, _, _ := strings.Cut(s, ".")
	name := strings.ToUpper(strings.TrimRight(first, " "))
	switch name {
	case "CON", "AUX", "NUL", "PRN", "CONIN$", "CONOUT$":
		return true
	}
	if strings.HasPrefix(name, "COM") || strings.HasPrefix(name, "LPT") {
		return utf8.RuneCountInString(name[3:]) == 1 && strings.Contains("123456789¹²³", name[3:])
	}
	return false
}

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '＿'
		}
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return r + 0xfee0
		}
		return r
	}, s)
	s = strings.TrimRight(s, ". ")
	if reserved(s) {
		first, ext, ok := strings.Cut(s, ".")
		s = strings.TrimRight(first, " ") + "_"
		if ok {
			s += "." + ext
		}
	}
	return s
}

func shorten(s string, max int) string {
	if len(s) <= max || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	half := max / 2
	return string(r[:half]) + "…" + string(r[len(r)-(max-half-1):])
}

const maxName = 120

// Sibling files and directories share the same case-insensitive namespace.
// Remember the next suffix so large groups of identical names stay linear.
type directory struct {
	name     string
	children map[string]*directory
	next     map[string]int
}

func (d *directory) unique(base, ext string) string {
	if d.next == nil {
		d.next = make(map[string]int)
	}
	limit := maxName - utf8.RuneCountInString(ext)
	name := shorten(base, limit) + ext
	original := strings.ToUpper(name)
	for n := d.next[original]; n != 0; n++ {
		suffix := "(" + strconv.Itoa(n) + ")"
		name = shorten(base, limit-len(suffix)) + suffix + ext
		if d.next[strings.ToUpper(name)] == 0 {
			d.next[original] = n + 1
			break
		}
	}
	d.next[strings.ToUpper(name)] = 1
	return name
}

func (d *directory) child(name string) *directory {
	if name == "" {
		name = "_"
	}
	key := strings.ToUpper(shorten(name, maxName))
	if sub := d.children[key]; sub != nil {
		return sub
	}
	if d.children == nil {
		d.children = make(map[string]*directory)
	}
	sub := &directory{name: d.unique(name, "")}
	d.children[key] = sub
	return sub
}

func (t template) path(root *directory, f *file, lang string) string {
	var path strings.Builder
	d := root
	for i, parts := range t {
		var b strings.Builder
		for _, p := range parts {
			if p.Key == "" {
				b.WriteString(p.Text)
			} else {
				b.WriteString(f.value(p.Key, lang))
			}
		}
		name := clean(b.String())
		if i < len(t)-1 {
			d = d.child(name)
			path.WriteString(d.name)
			path.WriteByte('/')
			continue
		}
		ext := ""
		if f.extension != "" {
			ext = "." + f.extension
			if len(name) >= len(ext) && strings.EqualFold(name[len(name)-len(ext):], ext) {
				ext = name[len(name)-len(ext):]
				name = clean(name[:len(name)-len(ext)])
			}
		}
		if name == "" {
			name = clean(f.name)
		}
		if name == "" {
			name = "_"
		}
		path.WriteString(d.unique(name, ext))
	}
	return path.String()
}
