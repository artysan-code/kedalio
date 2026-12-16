// Package frontmatter is the one place a page body's front matter is recognised and read: the `---` block at its start, its
// `key: value` lines, its `aka` names, and setting a key. It imports no other part of the core, so every package that
// reads a page can use it.
package frontmatter

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// blockRe is the front matter block: `---` on the first line, the closing `---` on a line of its own start (what
// follows it on that line stays in the text) and one newline after it if there is one. Only a body that starts with
// it has any: no leading blank line, and CRLF is not recognised (a caller that reads CRLF files converts first).
var blockRe = regexp.MustCompile(`^---\n((?s:.*?))\n---\n?`)

var (
	lineRe   = regexp.MustCompile(`^([A-Za-z_][\w-]*):\s*(.*?)\s*$`)
	quotedRe = regexp.MustCompile(`^["'](.*)["']$`)
)

// Split cuts body into the front matter's inside (between the two `---` lines), and the text after the block.
// ok is false, and text is the whole body, when body has no front matter or its block is not closed.
func Split(body string) (inner, text string, ok bool) {
	m := blockRe.FindStringSubmatchIndex(body)
	if m == nil {
		return "", body, false
	}
	return body[m[2]:m[3]], body[m[1]:], true
}

// Text is body without its front matter.
func Text(body string) string {
	_, text, _ := Split(body)
	return text
}

// End is the length of body's front matter block, 0 when it has none.
func End(body string) int {
	_, text, _ := Split(body)
	return len(body) - len(text)
}

// Fields returns the front matter's `key: value` lines, values as written (quotes taken off).
func Fields(body string) map[string]string {
	out := map[string]string{}
	inner, _, ok := Split(body)
	if !ok {
		return out
	}
	for _, l := range strings.Split(inner, "\n") {
		if kv := lineRe.FindStringSubmatch(l); kv != nil {
			out[kv[1]] = quotedRe.ReplaceAllString(kv[2], "$1")
		}
	}
	return out
}

// maxAka and maxAkaLen bound what a page can declare: a name is a handle, not a paragraph, and the list is read on every
// recall.
const (
	maxAka    = 8
	maxAkaLen = 80
)

// Aka returns the other names a page declares in its front matter `aka`: a list inline (`[a, b]`), a block list
// (`- a` lines) or one name.
func Aka(body string) []string { return listNamed(body, "aka", true) }

// AkaAll is Aka without the bounds on how many names and how long: every name as written, for a check that must see them all.
func AkaAll(body string) []string { return listNamed(body, "aka", false) }

// List is the list a page keeps under `key` in its front matter, in the forms Aka reads, with no bound on how many
// entries or how long.
func List(body, key string) []string { return listNamed(body, key, false) }

func listNamed(body, key string, bounded bool) []string {
	inner, _, ok := Split(body)
	if !ok {
		return nil
	}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(quotedRe.ReplaceAllString(strings.TrimSpace(s), "$1"))
		if s != "" && (!bounded || len(out) < maxAka && utf8.RuneCountInString(s) <= maxAkaLen) {
			out = append(out, s)
		}
	}
	inBlock, inFlow := false, false
	for _, l := range strings.Split(inner, "\n") {
		// a flow list over several lines is not read: its lines are skipped up to the closing bracket, never taken as names
		if inFlow {
			inFlow = !strings.Contains(l, "]")
			continue
		}
		if kv := lineRe.FindStringSubmatch(l); kv != nil {
			inBlock = false
			if kv[1] != key {
				continue
			}
			v := kv[2]
			switch {
			case v == "":
				inBlock = true
			case strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]"):
				for _, n := range splitList(v[1 : len(v)-1]) {
					add(n)
				}
			case strings.HasPrefix(v, "["):
				inFlow = true
			default:
				add(v)
			}
		} else if t := strings.TrimSpace(l); inBlock && strings.HasPrefix(t, "-") {
			add(strings.TrimPrefix(t, "-"))
		}
	}
	return out
}

// splitList cuts a flow list at its commas, except inside quotes: `"A, B", C` is two names.
func splitList(s string) []string {
	var out []string
	var quote rune
	start := 0
	for i, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == ',':
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// KV is one `key: value` to set in a front matter; a slice of them keeps the order keys are added in.
type KV struct{ Key, Value string }

// Set returns the body with the values set in its front matter (added, or replaced in place), the rest untouched.
func Set(body string, values ...KV) string {
	inner, text, ok := Split(body)
	var lines []string
	if ok {
		lines = strings.Split(inner, "\n")
	}
	for _, v := range values {
		found := false
		for i, l := range lines {
			if strings.HasPrefix(l, v.Key+":") {
				lines[i] = v.Key + ": " + v.Value
				found = true
				break
			}
		}
		if !found {
			lines = append(lines, v.Key+": "+v.Value)
		}
	}
	rest := strings.TrimLeft(body, "\n")
	if ok {
		rest = text
	}
	return "---\n" + strings.Join(lines, "\n") + "\n---\n" + rest
}
