package main

import (
	"path/filepath"
	"testing"

	"kedalio/core/instance"
)

func TestDefaultDataDirFollowsThePlatform(t *testing.T) {
	cases := []struct {
		goos, home, config, xdg, want string
		fails                         bool
	}{
		{goos: "linux", home: "/home/alice", want: "/home/alice/.local/share/kedalio"},
		{goos: "linux", home: "/home/alice", xdg: "/data/alice", want: "/data/alice/kedalio"},
		{goos: "linux", home: "/home/alice", xdg: "relative", want: "/home/alice/.local/share/kedalio"},
		{goos: "darwin", home: "/Users/alice", config: "/Users/alice/Library/Application Support", want: "/Users/alice/Library/Application Support/Kedalio"},
		{goos: "windows", config: `C:\Users\alice\AppData\Roaming`, want: filepath.Join(`C:\Users\alice\AppData\Roaming`, "Kedalio")},
		{goos: "linux", fails: true},
		{goos: "darwin", home: "/Users/alice", fails: true},
	}
	for _, c := range cases {
		got, err := defaultDataDir(c.goos, c.home, c.config, c.xdg)
		if (err != nil) != c.fails || got != c.want {
			t.Errorf("%+v: got %q, %v", c, got, err)
		}
	}
}

func TestNoneIsNoFolder(t *testing.T) {
	for given, want := range map[string]string{"": "", "none": "", "/mnt/disk": "/mnt/disk"} {
		if got := backupDir(given); got != want {
			t.Errorf("-backup-dir %q: %q, want %q", given, got, want)
		}
	}
}

func TestLocalCopiesAreMadeUnlessTheOwnerSaysNone(t *testing.T) {
	data := filepath.Join("home", "alice", "kedalio")
	for _, c := range []struct {
		dir      string
		keep     int
		want     string
		wantKeep int
		own      bool
	}{
		{"", 14, filepath.Join(data, "daily-backups"), ownCopies, true},
		{"", 2, filepath.Join(data, "daily-backups"), 2, true},
		{"/mnt/disk", 14, "/mnt/disk", 14, false},
		{"none", 14, "", 14, false},
	} {
		o := instance.Options{Data: data, BackupDir: c.dir, BackupKeep: c.keep}
		if keepOwnCopies(&o); o.BackupDir != c.want || o.BackupKeep != c.wantKeep || o.OwnBackups != c.own {
			t.Errorf("-backup-dir %q -backup-keep %d: %q, %d, own %v", c.dir, c.keep, o.BackupDir, o.BackupKeep, o.OwnBackups)
		}
	}
}
