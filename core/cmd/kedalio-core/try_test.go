package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kedalio/core/memory"
	"kedalio/core/tasks"
)

// A year after the release the example must still look like this week: nothing overdue, the weekdays right.
func TestTryOpensAnExampleDatedToday(t *testing.T) {
	ctx, dir := context.Background(), filepath.Join(t.TempDir(), "example")
	now := time.Now()
	var out bytes.Buffer
	if err := runTry(ctx, []string{"-data", dir}, &out, now); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{dir, "mcp.json", "What do I have to send"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the answer does not name %q:\n%s", want, out.String())
		}
	}
	d, err := openData(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	book, err := tasks.NewBook(memory.New(d, nil), d, "owner", time.UTC, "owner").List(ctx)
	if err != nil || len(book) == 0 {
		t.Fatalf("%d tasks, %v", len(book), err)
	}
	for _, task := range book {
		if task.Status != "done" && task.Due != "" && task.Due < now.UTC().Format(time.DateOnly) {
			t.Errorf("%q is overdue on the first day: %s", task.Title, task.Due)
		}
	}
}

func TestDatedExampleMovesByWholeWeeks(t *testing.T) {
	dir := t.TempDir()
	m, err := datedExample(tryExample, dir, time.Date(2028, 3, 2, 12, 0, 0, 0, time.UTC)) // a Thursday
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Created.Format(time.DateOnly); got != "2028-02-28" {
		t.Errorf("dated from %s, want the Monday 2028-02-28", got)
	}
	b, err := os.ReadFile(filepath.Join(dir, "clients", "two-moons-brewery.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range dayDate.FindAllStringSubmatch(string(b), -1) {
		if day, err := time.Parse(time.DateOnly, f[2]); err != nil || day.Weekday().String() != f[1]+"day" || day.Year() != 2028 {
			t.Errorf("%s", f[0])
		}
	}
}

func TestTryNeverOpensAFolderThatHoldsSomething(t *testing.T) {
	dir := t.TempDir()
	keep := filepath.Join(dir, "core.db")
	if err := os.WriteFile(keep, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runTry(context.Background(), []string{"-data", dir}, &bytes.Buffer{}, time.Now()); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Errorf("want a refusal, got %v", err)
	}
	if b, _ := os.ReadFile(keep); string(b) != "mine" {
		t.Error("the file that was there changed")
	}
}
