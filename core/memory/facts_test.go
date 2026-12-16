package memory

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestFactsOfReadsTheThreeKeysAndIgnoresAMalformedDay(t *testing.T) {
	got := FactsOf("---\norigin: https://example.com/a\nchecked: 2026-11-30\nuntil: 2026-02-30\n---\n# T\n")
	want := PageFacts{Origin: "https://example.com/a", Checked: "2026-11-30"}
	if got != want {
		t.Errorf("FactsOf = %+v, want %+v", got, want)
	}
	if !FactsOf("# T\n\nno front matter\n").IsZero() {
		t.Error("a page without the keys has facts")
	}
}

func TestValidDay(t *testing.T) {
	for s, want := range map[string]bool{"2026-12-16": true, "2028-02-29": true, "2026-02-29": false, "2026-1-5": false, "": false, "tomorrow": false, "2026-12-16 ": false} {
		if got := ValidDay(s); got != want {
			t.Errorf("ValidDay(%q) = %v", s, got)
		}
	}
}

func TestBadFactDaysCountsOnlyWhatTheWriteChanges(t *testing.T) {
	old := "---\nuntil: 2026-13-45\n---\n# T\n"
	if got := BadFactDays(old, old+"\nmore\n"); len(got) != 0 {
		t.Errorf("a malformed value left as it was is refused: %v", got)
	}
	if got := BadFactDays(old, "---\nuntil: 2026-14-45\n---\n# T\n"); got["until"] != "2026-14-45" {
		t.Errorf("a changed malformed value passed: %v", got)
	}
	if got := BadFactDays("# T\n", "---\nchecked: yesterday\n---\n# T\n"); got["checked"] != "yesterday" {
		t.Errorf("a new malformed value passed: %v", got)
	}
	if got := BadFactDays("# T\n", "---\nchecked: 2026-12-01\nuntil: 2026-12-31\n---\n# T\n"); len(got) != 0 {
		t.Errorf("real days refused: %v", got)
	}
}

func TestExpiredOnTheDayAfterUntilNotBefore(t *testing.T) {
	f := PageFacts{Until: "2026-12-15"}
	if f.ExpiredOn("2026-12-15") != "" || f.ExpiredOn("2026-12-16") != "2026-12-15" {
		t.Error("until is the last day that counts")
	}
}

func TestTheInferredMarkIsNotAFact(t *testing.T) {
	for _, mark := range []string{"(inferred)", "(dedotto)", "(deducido)", "(déduit)", "(abgeleitet)", "(deduzido)", "(Inferred)"} {
		if got := WithoutInferred("Il server sta a Milano " + mark); got != "Il server sta a Milano" {
			t.Errorf("%s: %q", mark, got)
		}
		a, b := "Il server sta a Milano.", "Il server sta a Milano "+mark+" (2026-10-26)"
		if DiffersInFact(a, b) {
			t.Errorf("%s makes a different fact", mark)
		}
	}
}

func factsPages(t *testing.T, s *Store, until string) {
	t.Helper()
	front := ""
	if until != "" {
		front = "---\nuntil: " + until + "\n---\n"
	}
	write(t, s, "infra/backup-vecchio.md", front+"# Piano backup notturno\n\n"+
		strings.Repeat("Il backup notturno copia i dischi del server su nastro. ", 8))
	write(t, s, "infra/backup.md", pageOf("Copie dei dischi", "Il piano: il backup notturno copia i dischi del server sul bucket."))
	for i := 0; i < 6; i++ {
		write(t, s, fmt.Sprintf("note/n%d.md", i), pageOf(fmt.Sprintf("Nota %d", i), fmt.Sprintf("Una nota sul gruppo numero %d.", i)))
	}
}

func TestRecallAPageAfterItsUntilRanksBelowTheCurrentOneAndSaysSo(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	s, ix := recallStore(t)
	factsPages(t, s, "2026-12-15")
	a := recall(t, s, ix, "piano backup notturno", RecallOptions{Budget: 4000, Now: now})
	if len(a.Pages) == 0 || a.Pages[0].Path != "infra/backup.md" {
		t.Fatalf("shown = %v", shown(a))
	}
	for _, p := range a.Pages {
		if p.Path == "infra/backup-vecchio.md" && p.Expired != "2026-12-15" {
			t.Errorf("expired = %q", p.Expired)
		}
		if p.Path == "infra/backup.md" && (p.Expired != "" || p.Origin != "" || p.Checked != "") {
			t.Errorf("a page with no keys carries %+v", p)
		}
	}
}

func TestRecallAPageOnItsUntilDayCountsAndAZoneMovesTheDay(t *testing.T) {
	now := time.Date(2026, 12, 15, 23, 30, 0, 0, time.UTC)
	s, ix := recallStore(t)
	factsPages(t, s, "2026-12-15")
	// the old page says the same and was written longer: with no demotion it leads
	a := recall(t, s, ix, "piano backup notturno", RecallOptions{Budget: 4000, Now: now})
	if len(a.Pages) == 0 || a.Pages[0].Path != "infra/backup-vecchio.md" || a.Pages[0].Expired != "" {
		t.Errorf("on its last day: shown = %v", shown(a))
	}
	// 23:30 UTC is already the 16th in Rome
	rome := time.FixedZone("CET", 3600)
	a = recall(t, s, ix, "piano backup notturno", RecallOptions{Budget: 4000, Now: now, Zone: rome})
	if len(a.Pages) == 0 || a.Pages[0].Path != "infra/backup.md" {
		t.Errorf("in the account's zone: shown = %v", shown(a))
	}
}

func TestRecallReturnsOriginAndChecked(t *testing.T) {
	s, ix := recallStore(t)
	write(t, s, "infra/rete.md", "---\norigin: https://example.com/rete\nchecked: 2026-12-01\n---\n# La rete di casa\n\nIl router della rete di casa sta nello studio.\n")
	a := recall(t, s, ix, "router della rete di casa", RecallOptions{Budget: 4000, Now: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)})
	if len(a.Pages) == 0 || a.Pages[0].Origin != "https://example.com/rete" || a.Pages[0].Checked != "2026-12-01" || a.Pages[0].Expired != "" {
		t.Errorf("pages = %+v", a.Pages)
	}
}

func TestRecallCutsALongOriginAndCountsIt(t *testing.T) {
	s, ix := recallStore(t)
	long := strings.Repeat("origine ", 60)
	write(t, s, "infra/rete.md", "---\norigin: "+long+"\n---\n# La rete di casa\n\nIl router della rete di casa sta nello studio.\n")
	a := recall(t, s, ix, "router della rete di casa", RecallOptions{Budget: 4000, Now: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)})
	if len(a.Pages) == 0 || len([]rune(a.Pages[0].Origin)) != 200 {
		t.Fatalf("pages = %+v", a.Pages)
	}
	if want := Tokens(a.Pages[0].Body) + 20 + Tokens(a.Pages[0].Origin); a.Tokens < want {
		t.Errorf("tokens %d do not count the origin (at least %d)", a.Tokens, want)
	}
}
