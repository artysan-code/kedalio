package main

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"kedalio/core/memory"
	"kedalio/core/mirror"
	"kedalio/core/tasks"
)

// examplesDir holds the example memories of docs/examples.md, one export folder each.
const examplesDir = "../../../examples"

// redate moves every date of the examples to this week and writes their manifests again. It is also what gives an
// edited page its new line in the manifest: `go test ./core/cmd/kedalio-core -run TestExamples -redate`.
var redate = flag.Bool("redate", false, "move the dates of examples/ to this week and write their manifests again")

var (
	isoDate = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}`)
	dayDate = regexp.MustCompile(`\b(Mon|Tues|Wednes|Thurs|Fri|Satur|Sun)day (\d{4}-\d{2}-\d{2})`)
	month   = regexp.MustCompile(`\b\d{1,2} (January|February|March|April|May|June|July|August|September|October|November|December)\b`)
)

// shiftDates moves every ISO date in a text by some days. The length of the text does not change.
func shiftDates(text string, days int) string {
	return isoDate.ReplaceAllStringFunc(text, func(s string) string {
		t, err := time.Parse(time.DateOnly, s)
		if err != nil {
			return s
		}
		return t.AddDate(0, 0, days).Format(time.DateOnly)
	})
}

// mondayOf is the Monday of a day's week, at midnight UTC.
func mondayOf(t time.Time) time.Time {
	t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return t.AddDate(0, 0, -(int(t.Weekday())+6)%7)
}

// redateExample moves an example by whole weeks, so that its weekdays stay right, and writes its manifest from the
// files that are there.
func redateExample(t *testing.T, dir string, now time.Time) {
	t.Helper()
	m, err := mirror.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	days := int(mondayOf(now).Sub(mondayOf(m.Created)).Hours() / 24)
	m.Created = mondayOf(now)
	for i, f := range m.Files {
		file := filepath.Join(dir, filepath.FromSlash(f.Path))
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		b = []byte(shiftDates(string(b), days))
		if err := os.WriteFile(file, b, 0o644); err != nil {
			t.Fatal(err)
		}
		m.Files[i] = mirror.HashBytes(f.Path, b)
		m.Files[i].Created, m.Files[i].Updated, m.Files[i].By = shiftDates(f.Created, days), shiftDates(f.Updated, days), f.By
	}
	// an export never writes over a manifest that is there
	if err := os.Remove(filepath.Join(dir, mirror.ManifestName)); err != nil {
		t.Fatal(err)
	}
	if err := mirror.WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
}

func TestShiftDatesMovesIsoDatesAndNothingElse(t *testing.T) {
	in := `t-20261221-abc123 is due 2026-12-28T09:00:00Z, Thursday 2026-12-31; 1500 euro, 10:00`
	want := `t-20261221-abc123 is due 2027-01-04T09:00:00Z, Thursday 2027-01-07; 1500 euro, 10:00`
	if got := shiftDates(in, 7); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// An example is the first thing a person sees of the memory, so it is held to more than «it imports»: nothing warned
// about or skipped, no link that leads nowhere, every weekday right, and nothing overdue in the week it is dated for.
func TestExamples(t *testing.T) {
	manifests, err := filepath.Glob(filepath.Join(examplesDir, "*", mirror.ManifestName))
	if err != nil || len(manifests) == 0 {
		t.Fatalf("no example in %s: %v", examplesDir, err)
	}
	for _, file := range manifests {
		dir := filepath.Dir(file)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			if *redate {
				redateExample(t, dir, time.Now())
			}
			checkExample(t, dir)
		})
	}
}

func checkExample(t *testing.T, dir string) {
	ctx := context.Background()
	m, pages, _, err := mirror.ReadFolder(dir)
	if err != nil {
		t.Fatalf("%v (after an edit: go test ./core/cmd/kedalio-core -run TestExamples -redate)", err)
	}
	if m.Created.Weekday() != time.Monday {
		t.Errorf("the example is dated %s: the dates count from a Monday", m.Created.Format("Monday 2006-01-02"))
	}
	for page, body := range pages {
		for _, d := range dayDate.FindAllStringSubmatch(body, -1) {
			if day, err := time.Parse(time.DateOnly, d[2]); err != nil || day.Weekday().String() != d[1]+"day" {
				t.Errorf("%s: %s is not a %sday", page, d[2], d[1])
			}
		}
		if s := month.FindString(body); s != "" {
			t.Errorf("%s: %q is a date -redate cannot move: write it as YYYY-MM-DD", page, s)
		}
	}

	data := t.TempDir()
	started(t, testOptions(data))
	var out bytes.Buffer
	if err := runImport(ctx, []string{"-data", data, dir}, &out); err != nil {
		t.Fatalf("import: %v\n%s", err, out.String())
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); len(lines) != 1 || !strings.Contains(lines[0], " 0 skipped)") {
		t.Errorf("a clean import says one line and skips nothing:\n%s", out.String())
	}

	d, err := openData(data)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	store := memory.New(d, nil)
	resolve, err := store.Resolver(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for page := range pages {
		links, err := store.Links(ctx, page, resolve)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range links.Out {
			if l.Path == "" {
				t.Errorf("%s: a link leads nowhere: %+v (a title with spaces needs an aka on its page)", page, l)
			}
		}
	}

	book, err := tasks.NewBook(store, d, "owner", time.UTC, "owner").List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	open, next := 0, m.Created.AddDate(0, 0, 7).Format(time.DateOnly)
	for _, task := range book {
		if task.Status == "done" || task.Status == "dropped" {
			continue
		}
		open++
		if task.Due != "" && task.Due < next {
			t.Errorf("%q is due %s: whoever imports on the last day of the week of %s finds it overdue",
				task.Title, task.Due, m.Created.Format(time.DateOnly))
		}
	}
	if open == 0 {
		t.Error("an example without an open task shows half of what Kedalio is")
	}
}
