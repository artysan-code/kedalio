package ui

import (
	"strings"
	"testing"
	"time"
)

var fixedNow = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

func locAt(code string) *loc {
	l := newLoc(code, fixedNow)
	l.zone = time.UTC
	return l
}

func TestLanguageFollowsTheDatabase(t *testing.T) {
	for in, want := range map[string]string{"It holds x. Answer in Italian.": "it", "Answer in english.": "en", "Answer in German.": "en", "": "en"} {
		if got := languageOf(in); got != want {
			t.Errorf("%q -> %q", in, got)
		}
	}
	for in, want := range map[string]string{"it": "it", "it_IT.UTF-8": "it", "Italian": "it", "en_US": "en", "de": "", "": ""} {
		if got := codeOf(in); got != want {
			t.Errorf("codeOf(%q) = %q", in, got)
		}
	}
}

func TestDatesAreSaidInWords(t *testing.T) {
	it, en := locAt("it"), locAt("en")
	if got := it.Date("2026-12-16"); got != "16 dicembre" {
		t.Error(got)
	}
	if got := en.Date("2026-03-02T10:00:00Z"); got != "2 March" {
		t.Error(got)
	}
	if got := it.Date("2025-03-02"); got != "2 marzo 2025" {
		t.Errorf("another year says the year: %q", got)
	}
	if got := it.Date("not a date"); got != "not a date" {
		t.Error(got)
	}
	at := func(d time.Duration) time.Time { return fixedNow.Add(-d) }
	for _, c := range []struct {
		d      time.Duration
		it, en string
	}{{10 * time.Second, "adesso", "now"}, {2 * time.Minute, "2 minuti fa", "2 minutes ago"}, {time.Minute + 20*time.Second, "1 minuto fa", "1 minute ago"},
		{90 * time.Minute, "oggi alle 10:30", "today at 10:30"}, {20 * time.Hour, "ieri alle 16:00", "yesterday at 16:00"}, {72 * time.Hour, "13 dicembre alle 12:00", "13 December at 12:00"}} {
		if got := it.Ago(at(c.d)); got != c.it {
			t.Errorf("it %v: %q want %q", c.d, got, c.it)
		}
		if got := en.Ago(at(c.d)); got != c.en {
			t.Errorf("en %v: %q want %q", c.d, got, c.en)
		}
	}
}

func TestEveryWordHasItsItalian(t *testing.T) {
	for k, w := range cat {
		if w[0] == "" {
			t.Errorf("%s has no English", k)
		}
		if w[1] == "" && k != "aux.you" {
			t.Errorf("%s has no Italian", k)
		}
		if strings.Count(w[0], "%") != strings.Count(w[1], "%") && w[1] != "" {
			t.Errorf("%s: the two languages fill a different number of values", k)
		}
	}
}

func TestActivityInWords(t *testing.T) {
	rows := []Activity{
		{At: "2026-12-16T11:59:00Z", By: "oauth:Claude Code", Tool: "memory_read", Paths: []string{"projects/app-fatture.md"}, Outcome: "ok"},
		{At: "2026-12-16T11:58:00Z", By: "oauth:ChatGPT", Tool: "memory_recall", Op: "search", Outcome: "nothing"},
		{At: "2026-12-16T11:57:00Z", By: "owner", Tool: "memory_list", Op: "due", Outcome: "ok"},
		{At: "2026-12-16T11:56:00Z", By: "owner", Tool: "memory_list", Op: "due", Outcome: "ok"},
		{At: "2026-12-16T11:55:00Z", By: "oauth:Claude Code", Tool: "memory_write", Op: "write", Paths: []string{"x.md"}, Outcome: "refused"},
		{At: "2026-12-15T09:00:00Z", By: "upkeep", Tool: "memory_upkeep", Outcome: "ok"},
	}
	say := func(g []actGroup) []string {
		var out []string
		for _, gr := range g {
			for _, it := range gr.Items {
				var b strings.Builder
				for _, p := range it.Parts {
					b.WriteString(p.Text)
				}
				out = append(out, b.String())
			}
		}
		return out
	}
	it := humanize(locAt("it"), "/s/x", rows, nil)
	got := say(it)
	want := []string{"Claude Code ha letto App fatture.", "ChatGPT ha cercato e non ha trovato niente.", "Hai guardato cosa ricontrollare.",
		"Claude Code ha scritto X, ma non gli è stato permesso.", "Il riordino notturno ha riordinato la memoria."}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %q want %q", i, got[i], want[i])
		}
	}
	if it[0].Day != "Oggi" || it[1].Day != "Ieri" {
		t.Errorf("days: %q %q", it[0].Day, it[1].Day)
	}
	if it[0].Items[2].Times != 2 {
		t.Errorf("two equal lines in a row are one with a count: %+v", it[0].Items[2])
	}
	if !strings.Contains(strings.Join(say(humanize(locAt("en"), "/s/x", rows, nil)), " "), "You looked at what to check again.") {
		t.Errorf("english: %q", say(humanize(locAt("en"), "/s/x", rows, nil)))
	}
	for _, g := range it {
		for _, x := range g.Items {
			for _, d := range x.Details {
				if strings.Contains(d.Value, "T11:") {
					t.Errorf("a raw stamp is in the details: %q", d.Value)
				}
			}
		}
	}
	// a page link carries its path escaped
	if h := it[0].Items[0].Parts[1].Href; h != "/s/x/page?path=projects%2Fapp-fatture.md" {
		t.Errorf("%q", h)
	}
}

func TestMarkdownIsReadAndNeverPassedOn(t *testing.T) {
	resolve := func(n string) string {
		if n == "shed" {
			return "projects/shed.md"
		}
		return ""
	}
	href := func(p string) string { return "/p?path=" + p }
	text := "# Title\n\nSome **bold** and *soft* text with `code` and [[shed]] and [[nowhere|there]].\nSecond line.\n\n- one\n- two\n\n1. a\n2. b\n\n> quoted\n\n```\n<script>x</script>\n```\n\n[bad](javascript:alert(1)) [ok](https://example.com/a) <b>raw</b> https://example.com/b\n"
	bs := parseMarkdown(text, 0, resolve, href)
	var kinds []string
	for _, b := range bs {
		kinds = append(kinds, b.Kind)
	}
	if strings.Join(kinds, " ") != "h p ul ol quote code p" {
		t.Fatalf("%v", kinds)
	}
	var links []string
	for _, b := range bs {
		for _, in := range b.Inl {
			if in.Href != "" {
				links = append(links, in.Href)
			}
		}
	}
	if strings.Join(links, " ") != "/p?path=projects/shed.md https://example.com/a https://example.com/b" {
		t.Errorf("links: %v", links)
	}
	if bs[5].Code != "<script>x</script>" {
		t.Errorf("code: %q", bs[5].Code)
	}
	last := inlineText(bs[6].Inl)
	if !strings.Contains(last, "javascript:alert(1)") || !strings.Contains(last, "<b>raw</b>") {
		t.Errorf("what is not a safe link stays text: %q", last)
	}
}

func TestWhyIKnowSitsBesideTheLines(t *testing.T) {
	runs := []Run{{Lines: 3, By: "owner", Day: "2026-12-01", Rev: 1}, {Lines: 2, By: "oauth:Claude Code", Day: "2026-12-10", Rev: 4}, {Lines: 2, By: "oauth:Claude Code", Day: "2026-12-10", Rev: 4}}
	body := "# T\n\nfirst\n\nsecond\n\nthird\n"
	bs := parseMarkdown(body, 0, func(string) string { return "" }, func(s string) string { return s })
	annotate(bs, runs, lineRuns(runs, strings.Count(body, "\n")+1))
	var notes []string
	for _, b := range bs {
		if b.Why != nil {
			notes = append(notes, b.Why.By+"|"+b.Why.Day)
		}
	}
	if strings.Join(notes, " ") != "owner|2026-12-01 oauth:Claude Code|2026-12-10" {
		t.Errorf("a note only where the writer changes: %v", notes)
	}
	if lineRuns(runs, 40) != nil {
		t.Error("runs that do not fit the page must not be laid on it")
	}
}

func TestGraphPlacesEveryNeighbourOnceAndKeepsTheKeyboardWay(t *testing.T) {
	p := &Page{Path: "projects/a.md", Title: "A",
		Out:  []Link{{Path: "projects/b.md", Rel: "uses"}, {Target: "ghost", Missing: true}},
		Back: []Link{{Path: "projects/b.md"}, {Path: "people/c.md"}},
		Rel:  []Link{{Path: "notes/d.md", Rel: "see also"}}}
	g := buildGraph(locAt("en"), "/s/x", p)
	if len(g.Nodes) != 5 { // the page, b (once), ghost, c, d
		t.Fatalf("%d nodes", len(g.Nodes))
	}
	var moves, centres int
	for _, n := range g.Nodes {
		if n.Center {
			centres++
			continue
		}
		if n.X < 0 || n.X > graphW || n.Y < 0 || n.Y > graphH {
			t.Errorf("%s is outside the drawing", n.Label)
		}
		if n.Href != "" {
			moves++
			if !strings.HasPrefix(n.Href, "/s/x/neighbors?path=") {
				t.Errorf("a node moves the drawing: %q", n.Href)
			}
		} else if !n.Missing {
			t.Errorf("%s has no way to move to it", n.Label)
		}
	}
	if centres != 1 || moves != 3 {
		t.Errorf("centres %d moves %d", centres, moves)
	}
	labels := ""
	for _, x := range g.Labels {
		labels += x.Text + ";"
	}
	if labels != "uses;see also;" {
		t.Errorf("the names of the ties: %q", labels)
	}
	many := &Page{Path: "p.md", Title: "P"}
	for i := 0; i < 30; i++ {
		many.Out = append(many.Out, Link{Path: "n" + strings.Repeat("x", i) + ".md"})
	}
	if g := buildGraph(locAt("en"), "/s/x", many); g.More != 24 || len(g.Nodes) != 7 {
		t.Errorf("too many neighbours: more %d nodes %d", g.More, len(g.Nodes))
	}
}
