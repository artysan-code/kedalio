package vault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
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
