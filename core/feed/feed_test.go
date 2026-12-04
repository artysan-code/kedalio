package feed

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var now = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

func lines(ics string) []string { return strings.Split(strings.TrimSuffix(ics, "\r\n"), "\r\n") }

func TestPrivateFeedSaysOnlyTaskDue(t *testing.T) {
	out := string(Render([]Item{{ID: "t-1", Title: "Pay the dentist, Dr. Smith; urgent", Due: "2026-12-10"}}, Private, now, time.UTC))
	for _, want := range []string{"BEGIN:VCALENDAR\r\n", "VERSION:2.0\r\n", "PRODID:", "BEGIN:VEVENT\r\n", "UID:t-1@kedalio\r\n",
		"DTSTAMP:20261204T000000Z\r\n", "DTSTART;VALUE=DATE:20261210\r\n", "SUMMARY:Task due\r\n", "END:VEVENT\r\n", "END:VCALENDAR\r\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "dentist") || strings.Contains(out, "Smith") {
		t.Errorf("a private feed leaks the title:\n%s", out)
	}
}

func TestItemWithNoUsableIDIsLeftOut(t *testing.T) {
	out := string(Render([]Item{{ID: "/_ ", Title: "x", Due: "2026-12-10"}, {ID: "t-3", Title: "y", Due: "2026-12-10"}}, Private, now, time.UTC))
	if strings.Contains(out, "UID:@kedalio") || strings.Count(out, "BEGIN:VEVENT") != 1 {
		t.Errorf("an empty UID was emitted:\n%s", out)
	}
}

func TestTitlesFeedEscapesAndTimedTaskIsInUTC(t *testing.T) {
	zone, _ := time.LoadLocation("Europe/Rome")
	out := string(Render([]Item{{ID: "t-2", Title: `a\b;c,d`, Due: "2026-12-10", Time: "09:30"}}, Titles, now, zone))
	if !strings.Contains(out, "SUMMARY:a\\\\b\\;c\\,d\r\n") {
		t.Errorf("escaping:\n%s", out)
	}
	if !strings.Contains(out, "DTSTART:20261210T083000Z\r\n") {
		t.Errorf("a timed task is the owner's local time in UTC:\n%s", out)
	}
}

func TestHostileTitlesCannotInjectProperties(t *testing.T) {
	for _, title := range []string{
		"x\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nEND:VALARM",
		"x\nBEGIN:VALARM", "x\rBEGIN:VALARM", "x BEGIN:VALARM", "x\u0085BEGIN:VALARM",
		"bell\x07nul\x00esc\x1b[31mdel\x7f", strings.Repeat("é世🙂", 200),
	} {
		out := string(Render([]Item{{ID: "t-3", Title: title, Due: "2026-12-10"}}, Titles, now, time.UTC))
		allowed := map[string]bool{"BEGIN": true, "END": true, "VERSION": true, "PRODID": true, "UID": true, "DTSTAMP": true,
			"DTSTART": true, "SUMMARY": true, "CALSCALE": true}
		for _, l := range lines(out) {
			if strings.HasPrefix(l, " ") {
				continue // a fold
			}
			name, _, _ := strings.Cut(l, ":")
			name, _, _ = strings.Cut(name, ";")
			if !allowed[name] || strings.Contains(l, "VALARM") && !strings.HasPrefix(l, "SUMMARY:") {
				t.Errorf("title %q makes the line %q", title, l)
			}
		}
		for _, r := range strings.ReplaceAll(out, "\r\n", "") {
			if r < 0x20 && r != 0 || r == 0 || r == 0x7f || r == 0x85 || r == 0x2028 || r == 0x2029 {
				t.Errorf("title %q leaves the control character %U", title, r)
			}
		}
		if !utf8.ValidString(out) {
			t.Errorf("title %q: invalid UTF-8", title)
		}
	}
}

func TestLinesFoldAtSeventyFiveOctetsOnRuneBoundaries(t *testing.T) {
	out := string(Render([]Item{{ID: "t-4", Title: strings.Repeat("é世🙂", 60), Due: "2026-12-10"}}, Titles, now, time.UTC))
	var summary strings.Builder
	for i, l := range lines(out) {
		if len(l) > 75 {
			t.Errorf("line %d is %d octets", i, len(l))
		}
		if !utf8.ValidString(l) {
			t.Errorf("line %d splits a rune: %q", i, l)
		}
		if strings.HasPrefix(l, "SUMMARY:") {
			summary.WriteString(l)
		} else if strings.HasPrefix(l, " ") && summary.Len() > 0 {
			summary.WriteString(l[1:])
		}
	}
	if !strings.Contains(summary.String(), strings.Repeat("é世🙂", 60)[:20]) || utf8.RuneCountInString(summary.String()) < 100 {
		t.Errorf("unfolded summary lost text: %q", summary.String())
	}
}

func TestAnItemWithABadDateIsLeftOut(t *testing.T) {
	out := string(Render([]Item{{ID: "a", Title: "x", Due: "tomorrow"}, {ID: "b", Title: "x", Due: "2026-12-10", Time: "late"}}, Private, now, time.UTC))
	if strings.Contains(out, "UID:a@") {
		t.Errorf("bad date kept:\n%s", out)
	}
	if !strings.Contains(out, "UID:b@kedalio") || !strings.Contains(out, "DTSTART;VALUE=DATE:20261210") {
		t.Errorf("a bad time falls back to the day:\n%s", out)
	}
}

func TestWindow(t *testing.T) {
	from, to := Window(now, time.UTC)
	if from != "2026-11-20" || to != "2027-12-04" {
		t.Errorf("window %s..%s", from, to)
	}
}
