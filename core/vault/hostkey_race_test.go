package vault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Clients started in the same instant on a new folder all get the one key, whole, and nothing is left beside it.
func TestFirstStartsAtOnceGetOneWholeKey(t *testing.T) {
	for _, links := range []bool{true, false} {
		if !links { // a filesystem without hard links (FAT, exFAT, some network shares)
			old := linkKey
			linkKey = func(string, string) error { return errors.ErrUnsupported }
			defer func() { linkKey = old }()
		}
		for range 100 {
			dir := t.TempDir()
			var wg sync.WaitGroup
			got, errs := make([][]byte, 8), make([]error, 8)
			for i := range got {
				wg.Go(func() { got[i], errs[i] = HostKey(dir, true) })
			}
			wg.Wait()
			onDisk, err := os.ReadFile(filepath.Join(dir, "kek"))
			if err != nil {
				t.Fatal(err)
			}
			for i := range got {
				if errs[i] != nil || !bytes.Equal(got[i], onDisk) {
					t.Fatalf("links %v: start %d: %v", links, i, errs[i])
				}
			}
			if left, _ := os.ReadDir(dir); len(left) != 1 {
				t.Fatalf("links %v: left in the folder: %v", links, left)
			}
		}
	}
}

// A lock left behind with a time in the future (a clock that was wrong) does not make the start wait for ever.
func TestAKeyLockFromTheFutureEndsTheWait(t *testing.T) {
	old := linkKey
	linkKey = func(string, string) error { return errors.ErrUnsupported }
	defer func() { linkKey = old }()
	dir := t.TempDir()
	lock := filepath.Join(dir, "kek.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(24 * time.Hour)
	if err := os.Chtimes(lock, later, later); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := HostKey(dir, true); done <- err }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "remove "+lock) {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		os.Remove(lock) // lets the loop end
		<-done
		t.Fatal("still waiting")
	}
}
