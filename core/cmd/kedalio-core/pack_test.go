package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kedalio/core/carry"
)

func TestPackAndUnpack(t *testing.T) {
	from := t.TempDir()
	started(t, testOptions(from))
	file := filepath.Join(t.TempDir(), "memory.kedalio")
	var out strings.Builder
	if err := runCarry(t.Context(), "pack", []string{"-data", from, file}, &out); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(file); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatal(st, err)
	}
	// a file that is there is never written over
	if err := runCarry(t.Context(), "pack", []string{"-data", from, file}, &out); !errors.Is(err, os.ErrExist) {
		t.Errorf("second pack: %v", err)
	}
	to := filepath.Join(t.TempDir(), "new")
	out.Reset()
	if err := runCarry(t.Context(), "unpack", []string{"-data", to, file}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "The memory is in "+to+", whole:") {
		t.Errorf("said: %s", out.String())
	}
	if err := runCarry(t.Context(), "unpack", []string{"-data", to, file}, &out); !errors.Is(err, carry.ErrNotEmpty) {
		t.Errorf("unpack over a memory: %v", err)
	}
	// a pack that fails leaves no file behind
	half := filepath.Join(t.TempDir(), "half")
	if err := runCarry(t.Context(), "pack", []string{"-data", t.TempDir(), half}, &out); err == nil || exists(half) {
		t.Errorf("pack of an empty folder: %v", err)
	}
	for _, args := range [][]string{{"-data", from}, {"-data", from, "a", "b"}} {
		if err := runCarry(t.Context(), "pack", args, &out); err == nil {
			t.Errorf("%v passed", args)
		}
	}
}
