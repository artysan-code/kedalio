package instance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Several clients of a local install start in the same instant on a new folder: all of them start, on one key, and the
// recovery code goes to first-run.txt, never to stderr for want of the file.
func TestClientsStartedAtOnceOnANewFolderAllStart(t *testing.T) {
	for round := range 6 { // a second each: the clients wait for one another
		data := filepath.Join(t.TempDir(), "data")
		if err := os.MkdirAll(data, 0o700); err != nil {
			t.Fatal(err)
		}
		o := Options{Data: data, Owner: "alice", Stdio: true, OwnBackups: true,
			BackupDir: filepath.Join(data, OwnBackupsDir), BackupEvery: 24 * time.Hour, BackupKeep: 3}
		ctx, stop := context.WithCancel(context.Background())
		var wg sync.WaitGroup
		insts, errs := make([]*Instance, 4), make([]error, 4)
		for i := range insts {
			wg.Go(func() { insts[i], errs[i] = o.Start(ctx) })
		}
		wg.Wait()
		stop()
		for i := range insts {
			if errs[i] != nil {
				t.Errorf("round %d, client %d: %v", round, i, errs[i])
			} else if err := insts[i].Close(); err != nil {
				t.Error(err)
			}
		}
		b, err := os.ReadFile(filepath.Join(data, firstRunFile))
		if err != nil || !strings.Contains(string(b), recoveryLabel) {
			t.Errorf("round %d: first-run.txt: %v", round, err)
		}
		if t.Failed() {
			return
		}
	}
}
