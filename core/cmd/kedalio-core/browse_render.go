package main

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Rendering of a memory page for the terminal (kedalio-core browse). Pure: the caller decides colour (TTY, NO_COLOR).
//
// Choices, all so that the output reads the same with and without colour:
//   - Front matter is shown as one compact dim line ("aka: … · kind: …"), not skipped: the aliases are what finds a page
//     and the reader should see them. It is wrapped like text.
//   - Headings: with colour the "#" markers go and the text is bold (level 1 also underlined); without colour the "#"
//     markers are kept, since they are the only cue left.
//   - Only the link number is coloured (one accent); a style never spans a wrap, so every line is self-contained.
//   - Width counts runes, not terminal cells: an accented letter is 1, a CJK character is also 1 (not 2).

const (
	sgrReset  = "\x1b[0m"
	sgrBold   = "\x1b[1m"
	sgrDim    = "\x1b[2m"
	sgrUnder  = "\x1b[4m"
	sgrAccent = "\x1b[36m"

	minRenderWidth = 20
	minTextWidth   = 8 // text room kept after a deep indent, so wrapping always makes progress
)

// One alternation so links are numbered in the order they appear: [[target]], [[target|label]], [text](url).
var (
	inlineLinkRe = regexp.MustCompile(`\[\[([^\[\]|]+)(?:\|([^\[\]]*))?\]\]|\[([^\[\]]+)\]\(([^)\s]+)\)`)
	listItemRe   = regexp.MustCompile(`^(\s*)([-*+]|\d+[.)])\s+(.*)$`)
	checkboxRe   = regexp.MustCompile(`^\[([ xX])\]\s+(.*)$`)
	headingRe    = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	fenceRe      = regexp.MustCompile("^\\s*(```|~~~)")
	ruleRe       = regexp.MustCompile(`^\s{0,3}(-{3,}|\*{3,}|_{3,})\s*$`) // RE2 has no backreference: one run of one character
)

// block is the paragraph being collected: its words are joined and wrapped when it ends.
type block struct {
	first, rest string // line prefixes: first line, continuation lines (hanging indent)
	text        []string
}

type renderer struct {
	width int
	color bool
	out   []string
	links []string
	index map[string]int
	cur   *block
}

// renderMarkdown turns a page into terminal lines of at most width runes (below 20: 20) and the link targets in the
// order of their numbers: [[x]] and [[x|label]] render as label[N], the same target reuses its N.
func renderMarkdown(md string, width int, color bool) (lines []string, links []string) {
	if width < minRenderWidth {
		width = minRenderWidth
	}
	r := &renderer{width: width, color: color, index: map[string]int{}}
	md = cleanText(strings.ReplaceAll(strings.ReplaceAll(md, "\r\n", "\n"), "\r", "\n"))
	src := strings.Split(md, "\n")
	src = r.frontMatter(src)

	inFence := false
	for _, l := range src {
		if inFence {
			if fenceRe.MatchString(l) {
				inFence = false
			}
			r.out = append(r.out, r.cut("    "+l)) // verbatim: no inline processing, cut so the width holds
			continue
		}
		trimmed := strings.TrimSpace(l)
		switch {
		case fenceRe.MatchString(l):
			r.flush()
			inFence = true
			r.out = append(r.out, r.cut("    "+l))
		case trimmed == "":
			r.flush()
			r.blank()
		case strings.HasPrefix(trimmed, "|"):
			r.flush()
			r.out = append(r.out, r.cut(l)) // tables as they are, cut at the width: wrapping would break the columns
		case ruleRe.MatchString(l):
			r.flush()
			r.out = append(r.out, r.style(strings.Repeat("-", min(r.width, 40)), sgrDim))
		case headingRe.MatchString(l):
			r.flush()
			r.heading(headingRe.FindStringSubmatch(l))
		case strings.HasPrefix(trimmed, ">"):
			r.flush()
			q := strings.TrimSpace(strings.TrimLeft(trimmed, "> "))
			r.cur = &block{first: "> ", rest: "> ", text: []string{q}}
		case listItemRe.MatchString(l):
			r.flush()
			r.item(listItemRe.FindStringSubmatch(l))
		default:
			if r.cur != nil {
				r.cur.text = append(r.cur.text, trimmed) // continuation of the item, quote or paragraph
			} else {
				r.flush()
				r.cur = &block{text: []string{trimmed}}
			}
		}
	}
	r.flush()

	for len(r.out) > 0 && r.out[len(r.out)-1] == "" {
		r.out = r.out[:len(r.out)-1]
	}
	return r.out, r.links
}

// frontMatter shows a leading "---" block as one dim line and returns the rest. Only "key: value" lines and the "- x"
// items under a key are read; no YAML parser, the page format is flat.
func (r *renderer) frontMatter(src []string) []string {
	if len(src) == 0 || strings.TrimSpace(src[0]) != "---" {
		return src
	}
	end := -1
	for i := 1; i < len(src); i++ {
		if strings.TrimSpace(src[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return src
	}
	var keys []string
	vals := map[string][]string{}
	last := ""
	for _, l := range src[1:end] {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if strings.HasPrefix(t, "- ") && last != "" {
			vals[last] = append(vals[last], strings.TrimSpace(t[2:]))
			continue
		}
		k, v, ok := strings.Cut(t, ":")
		if !ok {
			continue
		}
		last = strings.TrimSpace(k)
		keys = append(keys, last)
		if v = strings.TrimSpace(v); v != "" {
			vals[last] = []string{v}
		}
	}
	var pairs []string
	for _, k := range keys {
		pairs = append(pairs, k+": "+strings.Join(vals[k], ", "))
	}
	if len(pairs) > 0 {
		for _, l := range wrap(strings.Join(pairs, " · "), "", "", r.width) {
			r.out = append(r.out, r.style(l, sgrDim))
		}
		r.blank()
	}
	return src[end+1:]
}

func (r *renderer) heading(m []string) {
	level, text := len(m[1]), r.inline(m[2])
	prefix := ""
	if !r.color {
		prefix = m[1] + " "
	}
	for _, l := range wrap(text, prefix, strings.Repeat(" ", len(prefix)), r.width) {
		switch {
		case !r.color:
			r.out = append(r.out, l)
		case level == 1:
			r.out = append(r.out, sgrBold+sgrUnder+l+sgrReset)
		default:
			r.out = append(r.out, sgrBold+l+sgrReset)
		}
	}
}

func (r *renderer) item(m []string) {
	indent, marker, text := m[1], m[2], m[3]
	indent = strings.Repeat(" ", len(strings.ReplaceAll(indent, "\t", "    ")))
	if marker == "*" || marker == "+" {
		marker = "-"
	}
	prefix := indent + marker + " "
	if c := checkboxRe.FindStringSubmatch(text); c != nil {
		prefix += "[" + strings.ToLower(c[1]) + "] "
		text = c[2]
	}
	r.cur = &block{first: prefix, rest: strings.Repeat(" ", runeLen(prefix)), text: []string{text}}
}

// flush wraps the collected paragraph, with inline links numbered in reading order.
func (r *renderer) flush() {
	b := r.cur
	if b == nil {
		return
	}
	r.cur = nil
	r.out = append(r.out, wrap(r.inline(strings.Join(b.text, " ")), b.first, b.rest, r.width)...)
}

func (r *renderer) blank() {
	if len(r.out) > 0 && r.out[len(r.out)-1] != "" {
		r.out = append(r.out, "")
	}
}

func (r *renderer) style(s, sgr string) string {
	if !r.color || s == "" {
		return s
	}
	return sgr + s + sgrReset
}

// inline rewrites links; the number is the only coloured part, so a wrap cannot leave a style open.
func (r *renderer) inline(s string) string {
	return inlineLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		g := inlineLinkRe.FindStringSubmatch(m)
		if g[4] != "" {
			return g[3] + " <" + g[4] + ">"
		}
		target := linkTarget(g[1])
		label := strings.TrimSpace(g[2])
		if label == "" {
			label = strings.TrimSpace(g[1])
		}
		n, ok := r.index[target]
		if !ok {
			r.links = append(r.links, target)
			n = len(r.links)
			r.index[target] = n
		}
		num := "[" + strconv.Itoa(n) + "]"
		return label + r.style(num, sgrAccent)
	})
}

// cleanText replaces every control rune (ESC, BEL, DEL, the C1 range with U+009B) with U+FFFD, keeping tab and newline, so
// text from a page can never drive the terminal. It runs on everything that reaches the screen before the renderer adds
// its own SGR.
func cleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\t' && r != '\n' {
			return '�'
		}
		return r
	}, s)
}

// cleanLine is cleanText for a value that must stay on one line (a title, a path): tab and newline become spaces.
func cleanLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' {
			return ' '
		}
		return r
	}, cleanText(s))
}

// linkTarget is a link's target as the store reads it (memory.LinksIn, linkRe and stripMD in memory/store.go): cut at
// "#heading", trimmed, without ".md", so the number opens the page the link names.
func linkTarget(s string) string {
	s, _, _ = strings.Cut(s, "#")
	s = strings.TrimSpace(s)
	if len(s) >= 3 && strings.EqualFold(s[len(s)-3:], ".md") {
		s = s[:len(s)-3]
	}
	return s
}

// cut limits a verbatim line to the width with a trailing ellipsis; a tab counts as four spaces.
func (r *renderer) cut(l string) string {
	l = strings.ReplaceAll(l, "\t", "    ")
	if runeLen(l) <= r.width {
		return l
	}
	head, _ := cutVisible(l, r.width-1)
	return head + "…"
}

// visibleLen counts runes outside ANSI SGR sequences.
func visibleLen(s string) int {
	n, esc := 0, false
	for _, c := range s {
		switch {
		case esc:
			if c == 'm' {
				esc = false
			}
		case c == 0x1b:
			esc = true
		default:
			n++
		}
	}
	return n
}

func runeLen(s string) int { return len([]rune(s)) }

// wrap breaks text into lines of at most width visible runes, first line prefixed by first, the others by rest. A word
// is never split unless it alone is longer than the room, then it is cut at the room.
func wrap(text, first, rest string, width int) []string {
	words := strings.Fields(text)
	prefix := first
	room := func() int { return max(width-visibleLen(prefix), minTextWidth) }
	var lines []string
	line, used := "", 0
	emit := func() {
		lines = append(lines, prefix+line)
		prefix = rest
		line, used = "", 0
	}
	for _, w := range words {
		for visibleLen(w) > room() {
			if used > 0 {
				emit()
				continue
			}
			head, tail := cutVisible(w, room())
			line, used = head, room()
			emit()
			w = tail
		}
		switch {
		case used == 0:
			line, used = w, visibleLen(w)
		case used+1+visibleLen(w) <= room():
			line += " " + w
			used += 1 + visibleLen(w)
		default:
			emit()
			line, used = w, visibleLen(w)
		}
	}
	if used > 0 || len(lines) == 0 {
		emit()
	}
	return lines
}

// cutVisible splits s after n visible runes, keeping escape sequences whole.
func cutVisible(s string, n int) (head, tail string) {
	seen, esc := 0, false
	for i, c := range s {
		switch {
		case esc:
			if c == 'm' {
				esc = false
			}
		case c == 0x1b:
			esc = true
		default:
			if seen == n {
				return s[:i], s[i:]
			}
			seen++
		}
	}
	return s, ""
}
