package memory

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestStatsIsKeptBetweenWritesAndAWriteReadsItAgain(t *testing.T) {
	s, _ := memStore(t)
	s.Areas = AreasEN
	if _, err := s.Write(ctx, "notes/a.md", "# A\n\nOne two three.", "owner"); err != nil {
		t.Fatal(err)
	}
	first, err := s.Stats(ctx, nil, StatsLimits{})
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.Stats(ctx, nil, StatsLimits{})
	if err != nil || s.statsReads.Load() != 1 || !reflect.DeepEqual(first, again) {
		t.Fatalf("reads %d, err %v: a second call with no write read the pages again", s.statsReads.Load(), err)
	}
	// other limits are another answer
	if _, err := s.Stats(ctx, nil, StatsLimits{Weeks: 4}); err != nil || s.statsReads.Load() != 2 {
		t.Fatalf("reads %d, err %v after other limits", s.statsReads.Load(), err)
	}
	if _, err := s.Write(ctx, "notes/b.md", "# B\n\nFour five six.", "owner"); err != nil {
		t.Fatal(err)
	}
	after, err := s.Stats(ctx, nil, StatsLimits{Weeks: 4})
	if err != nil || s.statsReads.Load() != 3 || after.Pages != 2 {
		t.Fatalf("reads %d pages %d err %v: a write did not drop the kept answer", s.statsReads.Load(), after.Pages, err)
	}
}

func TestWeekStartIsTheMondayInUTC(t *testing.T) {
	for in, want := range map[string]string{
		"2026-12-07T10:00:00Z": "2026-12-07", // a Monday
		"2026-12-13T23:59:59Z": "2026-12-07", // the Sunday after
		"2026-12-14T00:00:00Z": "2026-12-14",
		"2026-01-01T00:00:00Z": "2025-12-29", // across the year
	} {
		at, _ := time.Parse(time.RFC3339, in)
		if got := WeekStart(at).Format("2006-01-02"); got != want {
			t.Errorf("%s: week %s, want %s", in, got, want)
		}
	}
}

func TestWeekCountsKeepsTheLastWeeksAndDropsTheRest(t *testing.T) {
	now, _ := time.Parse(time.RFC3339, "2026-12-09T12:00:00Z") // Wednesday
	got := weekCounts([]string{
		"2026-12-08T09:00:00.000Z", "2026-12-09T09:00:00.000Z", // this week
		"2026-12-01T09:00:00.000Z", // the week before
		"2026-11-17T09:00:00.000Z", // too old for 3 weeks
		"not a time",
	}, now, 3)
	if want := []int{0, 1, 2}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestStatsCountsAreasKindsLargestAndGrowthOfAMadeUpMemory(t *testing.T) {
	s, _ := memStore(t)
	s.Areas = AreasEN
	for path, body := range map[string]string{
		"notes/a.md":    "---\nkind: concept\n---\n# A\n\nOne two three.",
		"notes/b.md":    "# B\n\n" + strings.Repeat("word ", 10),
		"projects/p.md": "# P\n\nA project page here.",
		"tasks/t1.md":   "# Task\n\nNot a page.",
	} {
		if _, err := s.Write(ctx, path, body, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	st, err := s.Stats(ctx, nil, StatsLimits{})
	if err != nil {
		t.Fatal(err)
	}
	if st.Pages != 3 || st.Tasks != 1 {
		t.Errorf("pages %d tasks %d", st.Pages, st.Tasks)
	}
	if len(st.Areas) != 2 || st.Areas[0].Area != "notes" || st.Areas[0].Pages != 2 || st.Areas[1].Area != "projects" {
		t.Errorf("areas %+v", st.Areas)
	}
	if st.Kinds["concept"] != 2 || st.Kinds["entity"] != 1 {
		t.Errorf("kinds %v", st.Kinds)
	}
	if len(st.Largest) != 3 || st.Largest[0].Path != "notes/b.md" || st.Largest[0].Words != 11 {
		t.Errorf("largest %+v", st.Largest)
	}
	if st.DatabaseBytes <= 0 {
		t.Errorf("database bytes %d", st.DatabaseBytes)
	}
	// the three pages were written just now: they fall in the last week, the current one
	last := st.Weeks[StatsWeeks-1]
	if len(st.Weeks) != StatsWeeks || last.Pages != 3 || last.Revisions != 3 {
		t.Errorf("weeks %+v", st.Weeks)
	}
}
