package main

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

var sgrRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

const hostile = "# Head\x1b]0;x\x07ing\n\n" +
	"Text \x1b[2J clear, osc52 \x1b]52;c;aGk=\x07 bell \a c1 \u009b31m del \x7f end.\n\n" +
	"See [[tar\x1bget|la\x9bbel]] and [[plain\x07]].\n\n" +
	"```\ncode \x1b[2J \u009b0m \x07 line\n```\n\n" +
	"| a \x1b[2J | b |\n"

func TestRenderNeverPassesControlRunes(t *testing.T) {
	for _, color := range []bool{false, true} {
		lines, links := renderMarkdown(hostile, 30, color)
		all := strings.Join(append(append([]string{}, lines...), links...), "\n")
		if !color && strings.ContainsRune(all, 0x1b) {
			t.Errorf("escape without colour: %q", all)
		}
		plain := sgrRe.ReplaceAllString(all, "")
		for _, r := range plain {
			if r != '\n' && unicode.IsControl(r) {
				t.Fatalf("color=%v: control rune %U in %q", color, r, plain)
			}
		}
		for _, l := range lines {
			if n := visibleLen(l); n > 30 {
				t.Errorf("line of %d columns: %q", n, l)
			}
		}
	}
}

func TestCleanTextAndLine(t *testing.T) {
	if got := cleanText("a\x1b[2Jb\u009bc\x7fd\te\nf"); got != "a\uFFFD[2Jb\uFFFDc\uFFFDd\te\nf" {
		t.Errorf("cleanText = %q", got)
	}
	if got := cleanLine("a\tb\nc\x07"); got != "a b c\uFFFD" {
		t.Errorf("cleanLine = %q", got)
	}
}

func TestVerbatimLinesAreCutAtTheWidth(t *testing.T) {
	md := "| " + strings.Repeat("c", 60) + " |\n\n```\n" + strings.Repeat("x", 60) + "\n\tshort\n```\n"
	for _, color := range []bool{false, true} {
		lines, _ := renderMarkdown(md, 30, color)
		cut := 0
		for _, l := range lines {
			if n := visibleLen(l); n > 30 {
				t.Errorf("line of %d columns: %q", n, l)
			}
			if strings.HasSuffix(l, "…") {
				cut++
			}
		}
		if cut != 2 {
			t.Errorf("want 2 cut lines, got %d: %q", cut, lines)
		}
	}
}

func TestLinkNumbersOpenWhatTheStoreResolves(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	d, s, _, err := openMemory(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{
		"n/hub.md": "# Hub\n\nGo to [[n/a#section]] or [[n/b.md]] or [[n/a|again]].\n",
		"n/a.md":   "# Page A\n\nAlpha.\n",
		"n/b.md":   "# Page B\n\nBeta.\n",
	} {
		if _, err := s.Write(context.Background(), path, body, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	d.Close()

	if _, links := renderMarkdown("[[n/a#section]] [[ n/b.md ]] [[n/a|again]]", 40, false); len(links) != 2 || links[0] != "n/a" || links[1] != "n/b" {
		t.Errorf("targets = %q", links)
	}
	out := browseRun(t, dir, "ls n/h\n1\n1\n..\n2\nq\n")
	for _, want := range []string{"Page A (n/a.md)", "Alpha.", "Page B (n/b.md)", "Beta."} {
		if !strings.Contains(out, want) {
			t.Errorf("session lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "error:") {
		t.Errorf("a link did not open:\n%s", out)
	}
}
