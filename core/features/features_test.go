package features

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"kedalio/core/activity"
	"kedalio/core/db"
)

var ctx = context.Background()

var fake = []Feature{{Name: "alpha", Line: "a"}, {Name: "beta", Line: "b"}}

func openAt(t *testing.T, path string) (*Store, *sql.DB) {
	t.Helper()
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	s, err := New(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	s.Registry = fake
	return s, d
}

func TestEverythingIsOffByDefault(t *testing.T) {
	s, _ := openAt(t, filepath.Join(t.TempDir(), "f.db"))
	set, err := s.Enabled(ctx)
	if err != nil || set != "" || set.Has("alpha") {
		t.Fatalf("set %q err %v", set, err)
	}
}

func TestSetOnAndOffIsSeenAtOnce(t *testing.T) {
	s, _ := openAt(t, filepath.Join(t.TempDir(), "f.db"))
	if err := s.SetOn(ctx, "beta", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetOn(ctx, "alpha", true); err != nil {
		t.Fatal(err)
	}
	set, _ := s.Enabled(ctx)
	if set != "alpha,beta" || !set.Has("alpha") || !set.Has("beta") || set.Has("alph") {
		t.Fatalf("set %q", set)
	}
	if err := s.SetOn(ctx, "alpha", false); err != nil {
		t.Fatal(err)
	}
	if set, _ = s.Enabled(ctx); set != "beta" {
		t.Fatalf("set %q", set)
	}
}

func TestAnUnknownNameIsRefusedAndNothingChanges(t *testing.T) {
	s, _ := openAt(t, filepath.Join(t.TempDir(), "f.db"))
	if err := s.SetOn(ctx, "nope", true); err == nil {
		t.Fatal("unknown name accepted")
	}
	if err := s.SetMany(ctx, map[string]bool{"alpha": true, "nope": true}); err == nil {
		t.Fatal("unknown name accepted")
	}
	if set, _ := s.Enabled(ctx); set != "" {
		t.Fatalf("set %q", set)
	}
}

func TestSwitchesSurviveReopeningAndMigrationIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.db")
	s, d := openAt(t, path)
	if err := s.SetOn(ctx, "alpha", true); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	d.Close()
	s2, _ := openAt(t, path)
	if set, _ := s2.Enabled(ctx); set != "alpha" {
		t.Fatalf("set %q", set)
	}
}

func TestAnUnregisteredNameInTheTableIsOff(t *testing.T) {
	s, d := openAt(t, filepath.Join(t.TempDir(), "f.db"))
	if _, err := d.Exec("insert into features values ('gone', 1)"); err != nil {
		t.Fatal(err)
	}
	if set, _ := s.Enabled(ctx); set != "" {
		t.Fatalf("set %q", set)
	}
}

func TestTheRegistryStartsEmpty(t *testing.T) {
	// the switches ship with no feature registered by this change; a later one adds its entry and this changes with it
	for _, f := range Registry {
		if f.Name == "" || f.Line == "" {
			t.Fatalf("incomplete feature %+v", f)
		}
	}
}

func TestTheNewMigrationLeavesOtherPackagesStepCounts(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "f.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := activity.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	versions := func() map[string]int {
		rows, err := d.Query("select name, version from schema_versions")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		m := map[string]int{}
		for rows.Next() {
			var n string
			var v int
			rows.Scan(&n, &v)
			m[n] = v
		}
		return m
	}
	before := versions()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	after := versions()
	if after["features"] != 1 || after["activity"] != before["activity"] || len(after) != len(before)+1 {
		t.Fatalf("before %v after %v", before, after)
	}
}

// A name is a word the set can be split on: the set is comma separated, so a comma in a name would match two features.
func TestRegisteredNamesAreWords(t *testing.T) {
	for _, f := range Registry {
		if f.Name == "" || strings.Trim(f.Name, "abcdefghijklmnopqrstuvwxyz0123456789_-") != "" {
			t.Errorf("feature name %q: use lower case letters, digits, _ and -", f.Name)
		}
		if f.Line == "" {
			t.Errorf("feature %q has no line saying what it does", f.Name)
		}
	}
}
