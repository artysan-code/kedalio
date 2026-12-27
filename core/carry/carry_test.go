package carry

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kedalio/core/instance"
)

// memoryAt makes a real instance with a page in it.
func memoryAt(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ctx, stop := context.WithCancel(t.Context())
	i, err := instance.Options{Data: dir, Token: strings.Repeat("t", 32), Language: "English", Zone: "UTC"}.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := i.DB.ExecContext(ctx, "create table extra_of_a_later_version (x); insert into extra_of_a_later_version values (1), (2)"); err != nil {
		t.Fatal(err)
	}
	stop()
	i.Close()
	return dir
}

func TestCarry(t *testing.T) {
	from := memoryAt(t)
	var pkg bytes.Buffer
	m, err := Pack(t.Context(), from, "test", &pkg)
	if err != nil {
		t.Fatal(err)
	}
	if m.Rows["extra_of_a_later_version"] != 2 {
		t.Fatalf("%+v", m)
	}
	if left, _ := filepath.Glob(filepath.Join(from, ".pack-*")); len(left) != 0 {
		t.Fatal("left behind:", left)
	}

	to := filepath.Join(t.TempDir(), "new")
	if _, err := Unpack(t.Context(), bytes.NewReader(pkg.Bytes()), to); err != nil {
		t.Fatal(err)
	}
	// the very same key and rows, and it starts
	a, _ := os.ReadFile(filepath.Join(from, "kek"))
	b, _ := os.ReadFile(filepath.Join(to, "kek"))
	if !bytes.Equal(a, b) {
		t.Fatal("the key differs")
	}
	ctx, stop := context.WithCancel(t.Context())
	i, err := instance.Options{Data: to, Token: strings.Repeat("t", 32)}.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stop()
	i.Close()

	if _, err := Unpack(t.Context(), bytes.NewReader(pkg.Bytes()), to); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("wrote over a memory: %v", err)
	}
	// what an old database left behind would be played into the new one: it stays where it is, and nothing is put beside it
	for _, name := range []string{"core.db-wal", "core.db-shm", "core.db-journal"} {
		if !strings.Contains(ErrNotEmpty.Error(), name) {
			t.Errorf("the refusal does not name %s", name)
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Unpack(t.Context(), bytes.NewReader(pkg.Bytes()), dir); !errors.Is(err, ErrNotEmpty) {
			t.Errorf("unpacked beside %s: %v", name, err)
		}
		if left, _ := os.ReadDir(dir); len(left) != 1 {
			t.Errorf("beside %s: %v", name, left)
		}
	}
	// the memory is counted where it stays, not only where it was unpacked
	dir := t.TempDir()
	placed = func() {
		os.WriteFile(filepath.Join(dir, "core.db-wal"), bytes.Repeat([]byte("old"), 4096), 0o600)
		os.Truncate(filepath.Join(dir, "core.db"), 5000)
	}
	_, err = Unpack(t.Context(), bytes.NewReader(pkg.Bytes()), dir)
	placed = func() {}
	if err == nil || !strings.Contains(err.Error(), "keep the old one") {
		t.Errorf("a copy that does not open is said whole: %v", err)
	}
	// stopped by hand once the files have their names: the count still ends
	dir = t.TempDir()
	ctx, stop = context.WithCancel(t.Context())
	placed = stop
	_, err = Unpack(ctx, bytes.NewReader(pkg.Bytes()), dir)
	placed = func() {}
	if err != nil {
		t.Errorf("a whole copy is said broken: %v", err)
	}
	// cut short, or changed on the way: nothing is left in the folder
	for name, bad := range map[string][]byte{"cut": pkg.Bytes()[:pkg.Len()/2], "changed": flip(pkg.Bytes())} {
		dir := t.TempDir()
		if _, err := Unpack(t.Context(), bytes.NewReader(bad), dir); err == nil {
			t.Errorf("%s: passed", name)
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s: left %v", name, left)
		}
	}
	// a name that is a path
	var evil bytes.Buffer
	w := tar.NewWriter(&evil)
	w.WriteHeader(&tar.Header{Name: "../../kek", Size: 1, Mode: 0o600})
	w.Write([]byte("x"))
	w.Close()
	if _, err := Unpack(t.Context(), &evil, t.TempDir()); err == nil || !strings.Contains(err.Error(), "does not belong") {
		t.Fatalf("got %v", err)
	}
}

func flip(b []byte) []byte {
	b = bytes.Clone(b)
	b[len(b)-4096] ^= 1
	return b
}

func packed(t *testing.T) []byte {
	t.Helper()
	var pkg bytes.Buffer
	if _, err := Pack(t.Context(), memoryAt(t), "test", &pkg); err != nil {
		t.Fatal(err)
	}
	return pkg.Bytes()
}

// A folder that lost its memory still holds its copies and its recovery code: a new memory there would rotate them away.
func TestUnpackRefusesWhatALostMemoryLeft(t *testing.T) {
	pkg := packed(t)
	for _, name := range []string{"daily-backups/core-20260101T000000Z.db", "before-migration/core-20260101T000000Z.db", "backups/core-20260101T000000Z.db", "first-run.txt"} {
		dir := t.TempDir()
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Unpack(t.Context(), bytes.NewReader(pkg), dir)
		if err == nil || !strings.Contains(err.Error(), strings.Split(name, "/")[0]) || !strings.Contains(err.Error(), "another folder") {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "core.db")); err == nil {
			t.Errorf("%s: a memory was put beside it", name)
		}
	}
	// an empty folder of copies holds nothing to lose
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Unpack(t.Context(), bytes.NewReader(pkg), dir); err != nil {
		t.Fatal(err)
	}
}

// The database takes its name first, so a crash never leaves a key alone; and only what this run placed is taken back.
func TestUnpackTakesBackOnlyWhatItPlaced(t *testing.T) {
	pkg := packed(t)
	defer func() { placing = func(string) {} }()
	theirs := func(dir string, names ...string) {
		for _, n := range names {
			if err := os.WriteFile(filepath.Join(dir, n), []byte("theirs "+n), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	left := func(dir string) (out []string) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			out = append(out, string(b))
		}
		return out
	}
	// a core makes its key while ours takes its names
	dir := t.TempDir()
	placing = func(name string) {
		if name == "kek" {
			if _, err := os.Stat(filepath.Join(dir, "core.db")); err != nil {
				t.Error("the key is placed before the database")
			}
			theirs(dir, "kek")
		}
	}
	if _, err := Unpack(t.Context(), bytes.NewReader(pkg), dir); !errors.Is(err, ErrNotEmpty) {
		t.Fatal(err)
	}
	if got := left(dir); len(got) != 1 || got[0] != "theirs kek" {
		t.Errorf("left %d files", len(got))
	}
	// a whole core started before the first name was taken
	dir = t.TempDir()
	placing = func(name string) {
		if name == "core.db" {
			theirs(dir, "core.db", "kek")
		}
	}
	if _, err := Unpack(t.Context(), bytes.NewReader(pkg), dir); !errors.Is(err, ErrNotEmpty) {
		t.Fatal(err)
	}
	if got := left(dir); len(got) != 2 || got[0] != "theirs core.db" || got[1] != "theirs kek" {
		t.Errorf("left %d files", len(got))
	}
}

// A killed pack or unpack leaves its folder: the next one removes it after a day, and nothing else.
func TestAKilledRunsLeftoversAreSwept(t *testing.T) {
	pkg := packed(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "keep"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-25 * time.Hour)
	seed := func(dir string) {
		for _, name := range []string{".pack-123", ".unpack-456", ".pack-789", ".pack-mine"} {
			if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name, "core.db"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if name != ".pack-789" {
				os.Chtimes(filepath.Join(dir, name), old, old)
			}
		}
		if err := os.Symlink(outside, filepath.Join(dir, ".pack-111")); err != nil {
			t.Fatal(err)
		}
	}
	check := func(dir string) {
		t.Helper()
		for name, stays := range map[string]bool{".pack-123": false, ".unpack-456": false, ".pack-789": true, ".pack-mine": true, ".pack-111": true} {
			if _, err := os.Lstat(filepath.Join(dir, name)); (err == nil) != stays {
				t.Errorf("%s: %v", name, err)
			}
		}
		if _, err := os.Stat(filepath.Join(outside, "keep")); err != nil {
			t.Error("removed through a link")
		}
	}
	dir := memoryAt(t)
	seed(dir)
	if _, err := Pack(t.Context(), dir, "test", io.Discard); err != nil {
		t.Fatal(err)
	}
	check(dir)
	dir = t.TempDir()
	seed(dir)
	if _, err := Unpack(t.Context(), bytes.NewReader(pkg), dir); err != nil {
		t.Fatal(err)
	}
	check(dir)
}
