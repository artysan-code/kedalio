package carry

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
