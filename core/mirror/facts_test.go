package mirror

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kedalio/core/db"
	"kedalio/core/memory"
	"kedalio/core/projects"
)

func TestExportKeepsOriginCheckedAndUntilOfAPage(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := memory.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := projects.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	body := "---\norigin: https://example.com/spec\nchecked: 2026-11-30\nuntil: 2027-03-31\n---\n# Spec\n\nThe spec says so. (inferred)\n"
	if _, err := memory.New(d, nil).Write(ctx, "notes/spec.md", body, "alice"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "out")
	if err := Export(ctx, d, dir, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	_, got, _, err := ReadFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := memory.PageFacts{Origin: "https://example.com/spec", Checked: "2026-11-30", Until: "2027-03-31"}
	if f := memory.FactsOf(got["notes/spec.md"]); f != want {
		t.Errorf("read back %+v, want %+v", f, want)
	}
	if !strings.Contains(got["notes/spec.md"], "The spec says so. (inferred)") {
		t.Errorf("the inferred line did not come back: %q", got["notes/spec.md"])
	}
}
