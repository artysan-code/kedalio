//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// `pack - | head -c 100`: the reader goes away, and no copy of the database is left in the data folder.
func TestPackIntoAClosedPipeLeavesNoCopy(t *testing.T) {
	if data := os.Getenv("KEDALIO_TEST_PACK"); data != "" {
		if err := runCarry(context.Background(), "pack", []string{"-data", data, "-"}, os.Stderr); err != nil {
			os.Exit(3)
		}
		os.Exit(0)
	}
	data := t.TempDir()
	started(t, testOptions(data))
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	defer w.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestPackIntoAClosedPipeLeavesNoCopy$")
	cmd.Env = append(os.Environ(), "KEDALIO_TEST_PACK="+data)
	cmd.Stdout = w
	var exit *exec.ExitError
	if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("pack did not return its error: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(data, ".pack-*")); len(left) != 0 {
		t.Fatal("left behind:", left)
	}
}
