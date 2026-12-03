package mirror_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kedalio/core/mirror"
)

type stampCall struct{ page, created, updated, by string }

func editManifest(t *testing.T, dir string, edit func(*mirror.Manifest)) {
	t.Helper()
	mp := filepath.Join(dir, mirror.ManifestName)
	b, err := os.ReadFile(mp)
	if err != nil {
		t.Fatal(err)
	}
	var m mirror.Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	edit(&m)
	if b, err = json.Marshal(m); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mp, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func setMeta(m *mirror.Manifest, page string, f func(*mirror.ManifestFile)) {
	for i := range m.Files {
		if m.Files[i].Path == page {
			f(&m.Files[i])
		}
	}
}

func recordingSink(state mirror.State, calls *[]stampCall) mirror.Sink {
	ok := func(context.Context, string, string) (mirror.State, []string, error) { return state, nil, nil }
	return mirror.Sink{Check: ok, Write: ok,
		Stamp: func(_ context.Context, page, c, u, by string) error {
			*calls = append(*calls, stampCall{page, c, u, by})
			return nil
		}}
}

func TestImportStampsAPageThatIsThereWithTheSameTextToo(t *testing.T) {
	d := fixture(t)
	dir := filepath.Join(t.TempDir(), "out")
	if err := mirror.Export(context.Background(), d, dir, "t", time.Now()); err != nil {
		t.Fatal(err)
	}
	var calls []stampCall
	rep, err := mirror.Import(context.Background(), d, dir, recordingSink(mirror.Same, &calls), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Same) == 0 || len(rep.Written) != 0 || len(calls) != len(rep.Same) {
		t.Errorf("same %d written %d stamped %d", len(rep.Same), len(rep.Written), len(calls))
	}
	var differs []stampCall
	if _, err := mirror.Import(context.Background(), d, dir, recordingSink(mirror.Differs, &differs), time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(differs) != 0 {
		t.Errorf("a page with other content was stamped: %v", differs)
	}
}

func TestImportDoesNotTakeSeedAuthorFromTheManifest(t *testing.T) {
	d := fixture(t)
	dir := filepath.Join(t.TempDir(), "out")
	if err := mirror.Export(context.Background(), d, dir, "t", time.Now()); err != nil {
		t.Fatal(err)
	}
	editManifest(t, dir, func(m *mirror.Manifest) {
		setMeta(m, "views/open.md", func(f *mirror.ManifestFile) { f.By = "kedalio" })
		setMeta(m, "notes/alpha.md", func(f *mirror.ManifestFile) { f.By = "kedalio" })
	})
	var calls []stampCall
	if _, err := mirror.Import(context.Background(), d, dir, recordingSink(mirror.New, &calls), time.Now()); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, c := range calls {
		switch c.page {
		case "views/open.md":
			seen++
			if c.by != "" {
				t.Errorf("a view took the author kedalio")
			}
		case "notes/alpha.md":
			seen++
			if c.by != "kedalio" {
				t.Errorf("a note lost its author: %q", c.by)
			}
		}
	}
	if seen != 2 {
		t.Errorf("stamped %d of the two pages", seen)
	}
}

func TestImportRefusesFutureDatesAndCreatedAfterUpdatedBeforeWriting(t *testing.T) {
	d := fixture(t)
	for name, tc := range map[string]struct {
		edit func(*mirror.ManifestFile)
		want string
	}{
		"future":  {func(f *mirror.ManifestFile) { f.Updated = "2999-01-01T00:00:00Z" }, "future"},
		"swapped": {func(f *mirror.ManifestFile) { f.Created, f.Updated = "2026-02-01T00:00:00Z", "2026-01-01T00:00:00Z" }, "after it was updated"},
	} {
		dir := filepath.Join(t.TempDir(), "out")
		if err := mirror.Export(context.Background(), d, dir, "t", time.Now()); err != nil {
			t.Fatal(err)
		}
		editManifest(t, dir, func(m *mirror.Manifest) { setMeta(m, "notes/alpha.md", tc.edit) })
		var calls []stampCall
		sink := recordingSink(mirror.New, &calls)
		wrote := false
		sink.Write = func(context.Context, string, string) (mirror.State, []string, error) {
			wrote = true
			return mirror.New, nil, nil
		}
		_, err := mirror.Import(context.Background(), d, dir, sink, time.Now())
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v", name, err)
		}
		if wrote || len(calls) != 0 {
			t.Errorf("%s: something was written", name)
		}
	}
}
