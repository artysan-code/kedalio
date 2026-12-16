package memory

import (
	"errors"
	"fmt"
	"kedalio/core/db"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"kedalio/core/memory/search"
)

func dayAt(day string, hour int) func() time.Time {
	d, _ := time.Parse("2006-01-02", day)
	return func() time.Time { return d.Add(time.Duration(hour) * time.Hour) }
}

func asofFixture(t *testing.T) (*Store, *AsOfCache, time.Time) {
	t.Helper()
	s, _ := recallStore(t)
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	// day 1: plants and the invoice; day 3: the plants page is edited, the invoice deleted, a new page appears
	s.now = dayAt("2026-03-01", 9)
	write(t, s, "notes/plants.md", pageOf("Plants", "The ficus lives by the window."))
	write(t, s, "notes/invoice.md", pageOf("Invoice", "Invoice number seven is unpaid."))
	s.now = dayAt("2026-03-03", 9)
	write(t, s, "notes/plants.md", pageOf("Plants", "The ficus moved to the kitchen."))
	if err := s.Remove(ctx, "notes/invoice.md", "t"); err != nil {
		t.Fatal(err)
	}
	write(t, s, "notes/garden.md", pageOf("Garden", "The garden has a lemon tree."))
	c, err := NewAsOfCache(t.TempDir(), AsOfBuild{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return s, c, now
}

func TestAsOfShowsThePagesAsTheyWereAtTheEndOfTheDay(t *testing.T) {
	s, c, now := asofFixture(t)
	snap, release, err := c.Get(ctx, s, "2026-03-02", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if snap.Pages != 2 {
		t.Errorf("the pages of day 2: %d", snap.Pages)
	}
	if d, _ := snap.Store.Get(ctx, "notes/garden.md"); d != nil {
		t.Error("a page created after the day is in the snapshot")
	}
	if d, _ := snap.Store.Get(ctx, "notes/invoice.md"); d == nil {
		t.Error("a page deleted after the day is missing")
	}
	d, _ := snap.Store.Get(ctx, "notes/plants.md")
	if d == nil || !strings.Contains(d.Body, "by the window") || strings.Contains(d.Body, "kitchen") {
		t.Errorf("a page edited after the day does not show its old text: %+v", d)
	}
	// recall and search over the snapshot, unchanged
	ans, err := snap.Store.Recall(ctx, "ficus", RecallOptions{Index: snap.Index, Now: snap.End.Add(-time.Millisecond), Zone: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	if len(ans.Pages) == 0 || ans.Pages[0].Path != "notes/plants.md" || !strings.Contains(ans.Pages[0].Body, "by the window") {
		t.Errorf("recall of day 2: %+v", ans.Pages)
	}
	found, err := snap.Index.Search(ctx, "lemon", search.Options{Limit: 10})
	if err != nil || len(found.Results) != 0 {
		t.Errorf("search finds a page created later: %v %+v", err, found.Results)
	}
	found, err = snap.Index.Search(ctx, "unpaid", search.Options{Limit: 10})
	if err != nil || len(found.Results) != 1 {
		t.Errorf("search misses a page deleted later: %v %+v", err, found.Results)
	}
	// the live memory is untouched
	if d, _ := s.Get(ctx, "notes/plants.md"); d == nil || !strings.Contains(d.Body, "kitchen") {
		t.Error("the live page changed")
	}
}

func TestAsOfTheLastDayShowsTheCurrentMemory(t *testing.T) {
	s, c, now := asofFixture(t)
	snap, release, err := c.Get(ctx, s, "2026-03-03", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if d, _ := snap.Store.Get(ctx, "notes/invoice.md"); d != nil {
		t.Error("a page deleted on the day is in the snapshot")
	}
	if d, _ := snap.Store.Get(ctx, "notes/garden.md"); d == nil {
		t.Error("a page created on the day is missing")
	}
}

func TestAsOfRefusesWhatIsNotADayAndAFutureDay(t *testing.T) {
	s, c, now := asofFixture(t)
	for _, day := range []string{"", "yesterday", "2026-3-2", "2026-02-30", "2026-03-11"} {
		_, _, err := c.Get(ctx, s, day, time.UTC, now)
		var bad ErrAsOfDay
		if !errors.As(err, &bad) {
			t.Errorf("%q: %v", day, err)
		}
	}
}

func TestAsOfBeforeTheFirstRevisionHasNothing(t *testing.T) {
	s, c, now := asofFixture(t)
	if _, _, err := c.Get(ctx, s, "2026-02-28", time.UTC, now); !errors.Is(err, ErrNothingYet) {
		t.Errorf("a day before the first revision: %v", err)
	}
	if n := len(c.Files()); n != 0 {
		t.Errorf("a refused snapshot left %d files", n)
	}
}

func TestAsOfEndOfDayFollowsTheZone(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip("no zone data")
	}
	end, err := AsOfEnd("2026-03-02", rome, time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC))
	if err != nil || end.UTC().Format(time.RFC3339) != "2026-03-02T23:00:00Z" {
		t.Errorf("end of the day in Rome: %v %v", end, err)
	}
}

func TestAsOfTakesTheHighestRevisionNotTheLatestStamp(t *testing.T) {
	s, c, now := asofFixture(t)
	// the import moved the time of plants' current revision (rev 2) back to day 1: by time it is the older one, by
	// revision the newer, and the page was last what the newer says
	if err := s.SetStamps(ctx, "notes/plants.md", "", "2026-03-01T20:00:00Z", ""); err != nil {
		t.Fatal(err)
	}
	snap, release, err := c.Get(ctx, s, "2026-03-02", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	d, _ := snap.Store.Get(ctx, "notes/plants.md")
	if d == nil || !strings.Contains(d.Body, "kitchen") || d.Rev != 2 {
		t.Errorf("the highest revision with a stamp before the end of the day: %+v", d)
	}
}

func TestAsOfBuildsOnceForRequestsAtTheSameTimeAndKeepsTheSnapshot(t *testing.T) {
	s, c, now := asofFixture(t)
	var wg sync.WaitGroup
	snaps := make([]*Snapshot, 6)
	for i := range snaps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sn, release, err := c.Get(ctx, s, "2026-03-02", time.UTC, now)
			if err != nil {
				t.Error(err)
				return
			}
			defer release()
			snaps[i] = sn
		}()
	}
	wg.Wait()
	for _, sn := range snaps[1:] {
		if sn != snaps[0] {
			t.Fatal("two builds for one day")
		}
	}
	if n := len(c.Files()); n != 1 {
		t.Errorf("files: %d", n)
	}
	// a write after the day changes nothing in a snapshot of a past day: it is reused
	s.now = dayAt("2026-03-05", 9)
	write(t, s, "notes/new.md", pageOf("New", "later"))
	sn, release, err := c.Get(ctx, s, "2026-03-02", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if sn != snaps[0] {
		t.Error("a write after the day rebuilt the snapshot")
	}
}

func TestAsOfARedactionRebuilds(t *testing.T) {
	s, c, now := asofFixture(t)
	first, release, err := c.Get(ctx, s, "2026-03-02", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if _, err := s.Redact(ctx, "notes/plants.md", 1, func(b string) (string, int) {
		return strings.ReplaceAll(b, "window", "[redacted]"), 1
	}, false); err != nil {
		t.Fatal(err)
	}
	second, release, err := c.Get(ctx, s, "2026-03-02", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if second == first {
		t.Fatal("the snapshot was not rebuilt after a redaction")
	}
	if d, _ := second.Store.Get(ctx, "notes/plants.md"); d == nil || strings.Contains(d.Body, "window") {
		t.Errorf("the rebuilt snapshot still holds the redacted text: %+v", d)
	}
}

func TestAsOfEvictionDeletesTheFileAndStartUpCleansStaleOnes(t *testing.T) {
	s, c, now := asofFixture(t)
	c.Keep = 1
	for _, day := range []string{"2026-03-01", "2026-03-02"} {
		_, release, err := c.Get(ctx, s, day, time.UTC, now)
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	waitFiles(t, c, 1)
	c.Idle = time.Millisecond
	_, release, err := c.Get(ctx, s, "2026-03-02", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	release()
	waitFiles(t, c, 0)
	// a held snapshot is not deleted under its holder
	c.Idle = time.Hour
	snap, hold, err := c.Get(ctx, s, "2026-03-01", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if d, err := snap.Store.Get(ctx, "notes/plants.md"); err != nil || d == nil {
		t.Errorf("a held snapshot went away: %v", err)
	}
	hold()
	waitFiles(t, c, 0)
}

func waitFiles(t *testing.T, c *AsOfCache, want int) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if len(c.Files()) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("files: %d, want %d", len(c.Files()), want)
}

func TestAsOfASweepRemovesOldFilesOfAnEarlierRunAndKeepsFreshOnes(t *testing.T) {
	s, c, now := asofFixture(t)
	if _, _, err := c.Get(ctx, s, "2026-03-02", time.UTC, now); err != nil {
		t.Fatal(err)
	}
	old := c.Files()[0]
	when := time.Now().Add(-3 * time.Hour)
	os.Chtimes(old, when, when)
	c2, err := NewAsOfCache(strings.TrimSuffix(c.dir, "/asof"), AsOfBuild{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c2.Close)
	if _, _, err := c2.Get(ctx, s, "2026-03-01", time.UTC, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("an old file of an earlier run is still there")
	}
	// a fresh file may be another process's on a shared folder: it stays
	fresh := c2.Files()[0]
	c3, _ := NewAsOfCache(strings.TrimSuffix(c.dir, "/asof"), AsOfBuild{})
	t.Cleanup(c3.Close)
	if _, _, err := c3.Get(ctx, s, "2026-03-03", time.UTC, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("a fresh file was removed: %v", err)
	}
}

func TestAsOfNothingIsOnDiskBeforeTheFirstBuild(t *testing.T) {
	dir := t.TempDir()
	if _, err := NewAsOfCache(dir, AsOfBuild{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "asof")); err == nil {
		t.Error("the folder exists before any snapshot")
	}
}

func TestAsOfANewEntryIsNotEvictedWhileOthersAreHeld(t *testing.T) {
	s, c, now := asofFixture(t)
	var holds []func()
	for _, day := range []string{"2026-03-01", "2026-03-03", "2026-03-04"} {
		_, release, err := c.Get(ctx, s, day, time.UTC, now)
		if err != nil {
			t.Fatalf("%s: %v", day, err)
		}
		holds = append(holds, release)
	}
	sn, release, err := c.Get(ctx, s, "2026-03-05", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if d, err := sn.Store.Get(ctx, "notes/plants.md"); err != nil || d == nil {
		t.Errorf("the new snapshot is not usable: %v", err)
	}
	for _, h := range holds {
		h()
	}
	waitFiles(t, c, c.Keep)
}

// fileStores are two stores over one database file, as the core and the CLI are.
func fileStores(t *testing.T) (*Store, *Store) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "core.db")
	open := func() *Store {
		d, err := db.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		if err := Migrate(ctx, d); err != nil {
			t.Fatal(err)
		}
		ix, err := search.New(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		return italian(New(d, ix))
	}
	return open(), open()
}

func TestAsOfARedactionByAnotherStoreRebuildsTheRunningCache(t *testing.T) {
	a, b := fileStores(t)
	a.now = dayAt("2026-03-01", 9)
	write(t, a, "notes/plants.md", pageOf("Plants", "The ficus password is hunter2."))
	a.now = dayAt("2026-03-03", 9)
	write(t, a, "notes/plants.md", pageOf("Plants", "The ficus is fine."))
	c, err := NewAsOfCache(t.TempDir(), AsOfBuild{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	first, release, err := c.Get(ctx, a, "2026-03-02", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if d, _ := first.Store.Get(ctx, "notes/plants.md"); d == nil || !strings.Contains(d.Body, "hunter2") {
		t.Fatal("the fixture does not hold the secret")
	}
	if _, err := b.Redact(ctx, "notes/plants.md", 1, func(x string) (string, int) { return strings.ReplaceAll(x, "hunter2", "[redacted]"), 1 }, false); err != nil {
		t.Fatal(err)
	}
	second, release, err := c.Get(ctx, a, "2026-03-02", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if second == first {
		t.Fatal("a redaction made by another process did not rebuild the snapshot")
	}
	if d, _ := second.Store.Get(ctx, "notes/plants.md"); d == nil || strings.Contains(d.Body, "hunter2") {
		t.Errorf("the secret is still in the snapshot: %+v", d)
	}
}

func TestAsOfAnOlderDatabaseWithoutTheEpochTableOpensAndWorks(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	// as the release before made it: the memory's own steps and the moves, no asof table
	if err := db.Migrate(ctx, d, "memory", Migrations); err != nil {
		t.Fatal(err)
	}
	if err := migrateMoves(ctx, d); err != nil {
		t.Fatal(err)
	}
	ix, err := search.New(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	s := New(d, ix)
	if _, err := s.epoch(ctx); err == nil {
		t.Error("epoch read without a table")
	}
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	s.now = dayAt("2026-03-01", 9)
	write(t, s, "notes/a.md", pageOf("A", "text"))
	if err := s.SetStamps(ctx, "notes/a.md", "", "2026-03-01T10:00:00Z", ""); err != nil {
		t.Fatal(err)
	}
	if n, err := s.epoch(ctx); err != nil || n != 1 {
		t.Errorf("epoch after a stamp: %d", n)
	}
}

func TestAsOfManyDaysAtOnceAllAnswerAndOnlyKeepTheLastOnes(t *testing.T) {
	s, c, now := asofFixture(t)
	var wg sync.WaitGroup
	for i := 1; i <= 10; i++ {
		day := fmt.Sprintf("2026-03-%02d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			sn, release, err := c.Get(ctx, s, day, time.UTC, now)
			if err != nil {
				t.Errorf("%s: %v", day, err)
				return
			}
			if sn.Pages == 0 {
				t.Errorf("%s: empty", day)
			}
			release()
		}()
	}
	wg.Wait()
	waitFiles(t, c, c.Keep)
}

func TestAsOfADayThatHas23Hours(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip("no zone data")
	}
	s, _ := recallStore(t)
	// 2026-03-29 in Rome ends at 22:00 UTC (the clocks went forward that night)
	s.now = func() time.Time { return time.Date(2026, 3, 29, 21, 30, 0, 0, time.UTC) }
	write(t, s, "notes/in.md", pageOf("In", "kept before midnight"))
	s.now = func() time.Time { return time.Date(2026, 3, 29, 22, 30, 0, 0, time.UTC) }
	write(t, s, "notes/out.md", pageOf("Out", "kept after midnight"))
	c, err := NewAsOfCache(t.TempDir(), AsOfBuild{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	snap, release, err := c.Get(ctx, s, "2026-03-29", rome, time.Date(2026, 4, 5, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if d, _ := snap.Store.Get(ctx, "notes/in.md"); d == nil {
		t.Error("a page kept before the local midnight is missing")
	}
	if d, _ := snap.Store.Get(ctx, "notes/out.md"); d != nil {
		t.Error("a page kept after the local midnight is in")
	}
}

func TestAsOfAMovedPageIsAtItsOldPathBeforeTheMove(t *testing.T) {
	s, c, now := asofFixture(t)
	s.now = dayAt("2026-03-05", 9)
	write(t, s, "notes/plants-new.md", pageOf("Plants", "The ficus moved to the kitchen."))
	if err := s.Remove(ctx, "notes/plants.md", "t"); err != nil {
		t.Fatal(err)
	}
	for day, want := range map[string][2]bool{"2026-03-04": {true, false}, "2026-03-05": {false, true}} {
		snap, release, err := c.Get(ctx, s, day, time.UTC, now)
		if err != nil {
			t.Fatal(err)
		}
		old, _ := snap.Store.Get(ctx, "notes/plants.md")
		moved, _ := snap.Store.Get(ctx, "notes/plants-new.md")
		if (old != nil) != want[0] || (moved != nil) != want[1] {
			t.Errorf("%s: old %v, new %v", day, old != nil, moved != nil)
		}
		release()
	}
}

func TestAsOfTodayFollowsEveryWrite(t *testing.T) {
	s, c, _ := asofFixture(t)
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	s.now = dayAt("2026-03-10", 8)
	write(t, s, "notes/morning.md", pageOf("Morning", "coffee"))
	first, release, err := c.Get(ctx, s, "2026-03-10", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if d, _ := first.Store.Get(ctx, "notes/morning.md"); d == nil {
		t.Fatal("today's page is missing from today's snapshot")
	}
	s.now = dayAt("2026-03-10", 9)
	write(t, s, "notes/noon.md", pageOf("Noon", "lunch"))
	second, release, err := c.Get(ctx, s, "2026-03-10", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if second == first {
		t.Fatal("a write today did not rebuild today's snapshot")
	}
	if d, _ := second.Store.Get(ctx, "notes/noon.md"); d == nil {
		t.Error("the new page is missing")
	}
}
