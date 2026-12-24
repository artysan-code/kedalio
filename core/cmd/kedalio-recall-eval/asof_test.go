package main

import (
	"testing"
	"time"
)

// The fictional memory is written now, so its snapshot of today is all of it: asking the questions of today's end gives
// the answers the live memory gives, which says the snapshot is a faithful second copy for recall and search alike.
func TestAsOfTodayAnswersAsTheLiveMemoryDoes(t *testing.T) {
	now := time.Now().UTC()
	if now.Hour() == 23 && now.Minute() > 50 || now.Hour() == 0 && now.Minute() < 5 {
		t.Skip("too close to midnight: the pages and the day could differ")
	}
	day := now.Format("2006-01-02")
	pin := now.Add(48 * time.Hour).Format(time.RFC3339)
	_, live, _ := evalRun(t, "-testdata", fictionalMemory, "-zone", "UTC", "-now", pin)
	out, past, _ := evalRun(t, "-testdata", fictionalMemory, "-zone", "UTC", "-now", pin, "-as-of", day, "-timing")
	for _, mode := range []string{"recall", "search"} {
		// a past day's answer says so, and is that much longer
		was, is := past.Totals[mode], live.Totals[mode]
		was.Chars, is.Chars = 0, 0
		if was != is || was.Count != 59 || was.Errors != 0 {
			t.Errorf("%s: as of %s %+v, live %+v", mode, day, was, is)
		}
	}
	if past.Timing == nil || past.Timing.PagesInSnapshot == 0 || past.Timing.ColdBuildMS <= 0 || past.Timing.Questions != 126 {
		t.Errorf("timing: %+v\n%s", past.Timing, out)
	}
	if live.Timing != nil {
		t.Error("a run without -timing carries a timing")
	}
}

func TestAsOfWithAFutureDayIsAnError(t *testing.T) {
	_, res, _ := evalRun(t, "-testdata", fictionalMemory, "-zone", "UTC", "-as-of", "2999-01-01", "-mode", "search")
	if got := res.Totals["search"]; got.Errors == 0 {
		t.Errorf("a day that has not come was answered: %+v", got)
	}
}
