package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kedalio/core/instance"
	"kedalio/core/online"
)

// A memory used only from the web has no stdio core that would make its copies: the online server makes the same.
func TestTheOnlineServerKeepsTheDailyCopies(t *testing.T) {
	data := t.TempDir()
	started(t, testOptions(data))
	set := online.Settings{Open: true, Address: "https://kedalio.example.com"}
	if err := set.Save(data); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	ready, done := make(chan struct{}), make(chan error, 1)
	go func() { done <- (&onlineEnv{poll: 50 * time.Millisecond}).serve(ctx, data, ready) }()
	select {
	case <-ready:
	case err := <-done:
		t.Fatal(err)
	}
	var copies []string
	for range 200 {
		if copies, _ = filepath.Glob(filepath.Join(data, instance.OwnBackupsDir, "*.db")); len(copies) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if len(copies) != 1 {
		t.Errorf("copies: %v", copies)
	}
}

// On a person's computer the sign-in page says `kedalio-core pair` with no folder: it is this computer's memory.
func TestPairWithNoFolderFindsTheMemoryOfThisComputer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("KEDALIO_CORE_DATA", "")
	t.Chdir(t.TempDir())
	cfg, _ := os.UserConfigDir()
	data, err := defaultDataDir("linux", home, cfg, os.Getenv("XDG_DATA_HOME"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	started(t, testOptions(data))
	ctx, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stop()
	var out strings.Builder
	_ = runPair(ctx, []string{"-public-url", "https://kedalio.example.com"}, &out, true)
	if !strings.Contains(out.String(), "-") || strings.Contains(out.String(), "no memory") {
		t.Errorf("said: %s", out.String())
	}
}
