package ui

import (
	"net/url"
	"regexp"
	"strings"
)

// A page of the memory is Markdown written by the owner or by an assistant: the page reads it, it never passes its HTML
// on. This is a small reader of the part of Markdown the memory uses (headings, paragraphs, lists, quotes, code,
// emphasis, links and [[page links]]); everything it makes is a value for html/template to escape, and a link is made
// only for a page the core listed or an http(s) address.

type inline struct {
	Text, Href       string
	Strong, Em, Code bool
	External         bool
}

type block struct {
	Kind  string // p, h, ul, ol, quote, code, hr
	Level int    // 1 to 6 as written: the page's own title is the one h1
	Line  int    // the line of the page's text it starts at, for «why I know»
	Inl   []inline
	Items [][]inline
	Code  string
	Why   *whyNote
}

// whyNote says who wrote the lines a block starts at, when that is not who wrote the block before.
type whyNote struct {
	By, Day string
	Rev     int
	Unknown bool
}

var (
	reHeading = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	reHR      = regexp.MustCompile(`^\s*(-{3,}|\*{3,}|_{3,})\s*$`)
	reItem    = regexp.MustCompile(`^\s*([-*+]|\d+[.)])\s+(.*)$`)
	reOrdered = regexp.MustCompile(`^\s*\d+[.)]\s`)
	reWiki    = regexp.MustCompile(`^\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|([^\]]*))?\]\]`)
	reLink    = regexp.MustCompile(`^\[([^\]]+)\]\(([^)\s]+)\)`)
	reURL     = regexp.MustCompile(`^https?://[^\s<>)\]]+`)
)

// parseMarkdown reads text. first is the line of the page the text begins at; resolve names the page a [[link]] reaches
// ("" when none); pageHref makes the address of a page of the memory.
func parseMarkdown(text string, first int, resolve func(string) string, pageHref func(string) string) []block {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var out []block
	in := func(s string) []inline { return parseInline(s, resolve, pageHref) }
	for i := 0; i < len(lines); {
		l := lines[i]
		at := first + i
		switch {
		case strings.TrimSpace(l) == "":
			i++
		case strings.HasPrefix(strings.TrimSpace(l), "```"):
			var code []string
			i++
			for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
				code = append(code, lines[i])
				i++
			}
			i++
			out = append(out, block{Kind: "code", Line: at, Code: strings.Join(code, "\n")})
		case reHeading.MatchString(l):
			m := reHeading.FindStringSubmatch(l)
			out = append(out, block{Kind: "h", Level: len(m[1]), Line: at, Inl: in(m[2])})
			i++
		case reHR.MatchString(l):
			out = append(out, block{Kind: "hr", Line: at})
			i++
		case reItem.MatchString(l):
			b := block{Kind: "ul", Line: at}
			if reOrdered.MatchString(l) {
				b.Kind = "ol"
			}
			for i < len(lines) {
				if m := reItem.FindStringSubmatch(lines[i]); m != nil {
					b.Items = append(b.Items, in(m[2]))
					i++
				} else if strings.TrimSpace(lines[i]) != "" && strings.HasPrefix(lines[i], " ") && len(b.Items) > 0 {
					last := &b.Items[len(b.Items)-1]
					*last = append(*last, in(" "+strings.TrimSpace(lines[i]))...)
					i++
				} else {
					break
				}
			}
			out = append(out, b)
		case strings.HasPrefix(l, ">"):
			var q []string
			for i < len(lines) && strings.HasPrefix(lines[i], ">") {
				q = append(q, strings.TrimSpace(strings.TrimPrefix(lines[i], ">")))
				i++
			}
			out = append(out, block{Kind: "quote", Line: at, Inl: in(strings.Join(q, "\n"))})
		case strings.HasPrefix(strings.TrimSpace(l), "|"):
			var rows []string
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|") {
				rows = append(rows, lines[i])
				i++
			}
			out = append(out, block{Kind: "code", Line: at, Code: strings.Join(rows, "\n")})
		default:
			var p []string
			for i < len(lines) && strings.TrimSpace(lines[i]) != "" && !reHeading.MatchString(lines[i]) && !reItem.MatchString(lines[i]) &&
				!strings.HasPrefix(lines[i], ">") && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```") && !reHR.MatchString(lines[i]) {
				p = append(p, lines[i])
				i++
			}
			out = append(out, block{Kind: "p", Line: at, Inl: in(strings.Join(p, "\n"))})
		}
	}
	return out
}

// parseInline reads emphasis, code and links. Unclosed marks are text.
func parseInline(s string, resolve func(string) string, pageHref func(string) string) []inline {
	var out []inline
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			out = append(out, inline{Text: buf.String()})
			buf.Reset()
		}
	}
	for i := 0; i < len(s); {
		rest := s[i:]
		switch {
		case rest[0] == '`':
			if j := strings.IndexByte(rest[1:], '`'); j > 0 {
				flush()
				out = append(out, inline{Text: rest[1 : 1+j], Code: true})
				i += j + 2
				continue
			}
		case strings.HasPrefix(rest, "**"):
			if j := strings.Index(rest[2:], "**"); j > 0 {
				flush()
				out = append(out, inline{Text: rest[2 : 2+j], Strong: true})
				i += j + 4
				continue
			}
		case rest[0] == '*' || rest[0] == '_':
			if j := strings.IndexByte(rest[1:], rest[0]); j > 0 && !strings.HasPrefix(rest[1:], " ") && (i == 0 || s[i-1] == ' ' || s[i-1] == '\n') {
				flush()
				out = append(out, inline{Text: rest[1 : 1+j], Em: true})
				i += j + 2
				continue
			}
		case strings.HasPrefix(rest, "[["):
			if m := reWiki.FindStringSubmatch(rest); m != nil {
				label := prettyPath(strings.TrimSpace(m[1]) + ".md")
				if m[2] != "" {
					label = m[2]
				}
				flush()
				if p := resolve(m[1]); p != "" {
					out = append(out, inline{Text: label, Href: pageHref(p)})
				} else {
					out = append(out, inline{Text: label})
				}
				i += len(m[0])
				continue
			}
		case rest[0] == '[':
			if m := reLink.FindStringSubmatch(rest); m != nil && safeURL(m[2]) {
				flush()
				out = append(out, inline{Text: m[1], Href: m[2], External: true})
				i += len(m[0])
				continue
			}
		case strings.HasPrefix(rest, "http"):
			if m := reURL.FindString(rest); m != "" && safeURL(m) {
				flush()
				out = append(out, inline{Text: m, Href: m, External: true})
				i += len(m)
				continue
			}
		}
		buf.WriteByte(s[i])
		i++
	}
	flush()
	return out
}

// safeURL is an http or https address with a host and no user name: the only kind of outside link the page makes.
func safeURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
}

// splitRuns says, for each line of the page, which run of «who wrote it» it belongs to (an index into runs, -1 when the
// runs do not fit the page). The runs are consecutive lines in page order.
func lineRuns(runs []Run, total int) []int {
	n := 0
	for _, r := range runs {
		n += r.Lines
	}
	if len(runs) == 0 || n < total-2 || n > total+2 {
		return nil
	}
	idx := make([]int, 0, n)
	for i, r := range runs {
		for k := 0; k < r.Lines; k++ {
			idx = append(idx, i)
		}
	}
	return idx
}

// annotate puts a «why I know» on a block when the lines it starts at were written by someone else, or on another day,
// than the block before.
func annotate(blocks []block, runs []Run, idx []int) {
	if idx == nil {
		return
	}
	prev := -1
	for i := range blocks {
		if blocks[i].Line < 0 || blocks[i].Line >= len(idx) {
			continue
		}
		r := runs[idx[blocks[i].Line]]
		key := idx[blocks[i].Line]
		if prev >= 0 && sameWriter(runs[prev], r) {
			prev = key
			continue
		}
		prev = key
		blocks[i].Why = &whyNote{By: r.By, Day: r.Day, Rev: r.Rev, Unknown: r.UnknownBefore != ""}
		if r.UnknownBefore != "" {
			blocks[i].Why.Day = r.UnknownBefore
		}
	}
}

func sameWriter(a, b Run) bool {
	return a.By == b.By && a.Day == b.Day && a.UnknownBefore == b.UnknownBefore
}
