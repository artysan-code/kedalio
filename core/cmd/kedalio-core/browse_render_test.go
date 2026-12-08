package main

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRenderMarkdownPlain(t *testing.T) {
	long := strings.Repeat("x", 30)
	tests := []struct {
		name  string
		md    string
		width int
		lines []string
		links []string
	}{
		{name: "empty page", md: "", width: 40},
		{name: "only blank lines", md: "\n\n  \n", width: 40},
		{
			name:  "wrap on words",
			md:    "alpha beta gamma delta epsilon zeta eta theta iota kappa",
			width: 20,
			lines: []string{"alpha beta gamma", "delta epsilon zeta", "eta theta iota kappa"},
		},
		{
			name:  "soft line breaks join, blank line separates",
			md:    "one\ntwo\n\nthree",
			width: 40,
			lines: []string{"one two", "", "three"},
		},
		{
			name:  "very long word is cut at the width, short ones stay whole",
			md:    "ab " + long + " cd",
			width: 20,
			lines: []string{"ab", "xxxxxxxxxxxxxxxxxxxx", "xxxxxxxxxx cd"},
		},
		{
			name:  "width below 20 counts as 20",
			md:    "aaaa bbbb cccc dddd eeee ffff",
			width: 5,
			lines: []string{"aaaa bbbb cccc dddd", "eeee ffff"},
		},
		{
			name:  "runes count as one",
			md:    "àèìòù àèìòù àèìòù àèìòù 日本語日本語",
			width: 20,
			lines: []string{"àèìòù àèìòù àèìòù", "àèìòù 日本語日本語"},
		},
		{
			name:  "headings keep their markers without colour",
			md:    "# Title\n\n## Part two",
			width: 40,
			lines: []string{"# Title", "", "## Part two"},
		},
		{
			name:  "front matter is one compact line",
			md:    "---\naka: [Qualificatore, Lead]\nkind: project\n---\n\n# Lead\n\nBody.",
			width: 60,
			lines: []string{"aka: [Qualificatore, Lead] · kind: project", "", "# Lead", "", "Body."},
		},
		{
			name:  "front matter block list and wrap",
			md:    "---\naka:\n  - Alice Example\n  - A. Example\nkind: person\n---\nText",
			width: 24,
			lines: []string{"aka: Alice Example, A.", "Example · kind: person", "", "Text"},
		},
		{
			name:  "an unclosed front matter is not swallowed",
			md:    "---\nnot closed",
			width: 20,
			lines: []string{"--------------------", "not closed"},
		},
		{
			name:  "wiki links numbered, target reused, label kept",
			md:    "See [[people/alice]] and [[projects/acme|Acme]], then [[people/alice|her]] again.",
			width: 80,
			lines: []string{"See people/alice[1] and Acme[2], then her[1] again."},
			links: []string{"people/alice", "projects/acme"},
		},
		{
			name:  "numbering continues across blocks in reading order",
			md:    "# About [[a]]\n\n- [[b]] and [[a]]\n- [[c|see c]]",
			width: 80,
			lines: []string{"# About a[1]", "", "- b[2] and a[1]", "- see c[3]"},
			links: []string{"a", "b", "c"},
		},
		{
			name:  "markdown link shows its url",
			md:    "Read [the docs](https://example.com/docs) now.",
			width: 80,
			lines: []string{"Read the docs <https://example.com/docs> now."},
		},
		{
			name:  "lists, nested, hanging indent and checkboxes",
			md:    "- one two three four five six\n  - nested [ ] not a box\n  * [x] done item\n- [ ] todo item that is quite long to wrap\n1. first\n2) second",
			width: 20,
			lines: []string{
				"- one two three four",
				"  five six",
				"  - nested [ ] not a",
				"    box",
				"  - [x] done item",
				"- [ ] todo item that",
				"      is quite long",
				"      to wrap",
				"1. first",
				"2) second",
			},
		},
		{
			name:  "code fence untouched: no wrap, no links",
			md:    "Before\n\n```go\nfunc a() { return [[not|link]] } // " + strings.Repeat("w ", 20) + "\n    indented\n```\n\nAfter [[x]]",
			width: 20,
			lines: []string{
				"Before",
				"",
				"    ```go",
				"    func a() { return [[not|link]] } // " + strings.Repeat("w ", 20),
				"        indented",
				"    ```",
				"",
				"After x[1]",
			},
			links: []string{"x"},
		},
		{
			name:  "table as is",
			md:    "| a | b |\n|---|---|\n| [[x]] | a very long cell that would wrap if it were text |",
			width: 20,
			lines: []string{"| a | b |", "|---|---|", "| [[x]] | a very long cell that would wrap if it were text |"},
		},
		{
			name:  "block quote",
			md:    "> a quoted line that is long enough\n> to wrap",
			width: 20,
			lines: []string{"> a quoted line that", "> is long enough", "> to wrap"},
		},
		{
			name:  "rule and crlf",
			md:    "a\r\n\r\n---\r\n\r\nb",
			width: 20,
			lines: []string{"a", "", "--------------------", "", "b"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines, links := renderMarkdown(tt.md, tt.width, false)
			if !reflect.DeepEqual(lines, tt.lines) && (len(lines) > 0 || len(tt.lines) > 0) {
				t.Errorf("lines:\n got %q\nwant %q", lines, tt.lines)
			}
			if !reflect.DeepEqual(links, tt.links) && (len(links) > 0 || len(tt.links) > 0) {
				t.Errorf("links: got %q want %q", links, tt.links)
			}
			for _, l := range lines {
				if strings.Contains(l, "\x1b") {
					t.Errorf("escape code without colour: %q", l)
				}
			}
		})
	}
}

func TestRenderMarkdownColor(t *testing.T) {
	md := "---\nkind: note\n---\n# Big\n\n## Small\n\nSee [[a|alpha]] and [[a]].\n\n```\n[[a]] **raw**\n```"
	lines, links := renderMarkdown(md, 40, true)
	want := []string{
		"\x1b[2mkind: note\x1b[0m",
		"",
		"\x1b[1m\x1b[4mBig\x1b[0m",
		"",
		"\x1b[1mSmall\x1b[0m",
		"",
		"See alpha\x1b[36m[1]\x1b[0m and a\x1b[36m[1]\x1b[0m.",
		"",
		"    ```",
		"    [[a]] **raw**",
		"    ```",
	}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("lines:\n got %q\nwant %q", lines, want)
	}
	if !reflect.DeepEqual(links, []string{"a"}) {
		t.Errorf("links: %q", links)
	}
}

// The width is of what is seen: escape codes must not make a line wrap earlier, nor a line overflow.
func TestRenderMarkdownColorWidth(t *testing.T) {
	md := "[[a]] [[b]] [[c]] [[d]] [[e]] [[f]] [[g]] [[h]] " + strings.Repeat("word ", 12) + strings.Repeat("y", 50)
	for _, color := range []bool{false, true} {
		lines, _ := renderMarkdown(md, 30, color)
		for _, l := range lines {
			if n := visibleLen(l); n > 30 {
				t.Errorf("color=%v: %d runes in %q", color, n, l)
			}
			if color && strings.Contains(l, "\x1b") && strings.Count(l, "\x1b[0m") != strings.Count(l, "\x1b[")-strings.Count(l, "\x1b[0m") {
				t.Errorf("unbalanced style in %q", l)
			}
		}
		if got := strings.Join(lines, "\n"); utf8.RuneCountInString(got) == 0 {
			t.Error("no output")
		}
	}
	plain, _ := renderMarkdown(md, 30, false)
	colored, _ := renderMarkdown(md, 30, true)
	if len(plain) != len(colored) {
		t.Errorf("colour changed the wrapping: %d lines vs %d", len(plain), len(colored))
	}
}
