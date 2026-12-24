package main

import (
	"path/filepath"
	"testing"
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

func TestLocalCopiesAreMadeUnlessTheOwnerSaysNone(t *testing.T) {
	data := filepath.Join("home", "alice", "kedalio")
	for _, c := range []struct {
		dir      string
		keep     int
		want     string
		wantKeep int
	}{
		{"", 14, filepath.Join(data, "backups"), ownCopies},
		{"", 2, filepath.Join(data, "backups"), 2},
		{"/mnt/disk", 14, "/mnt/disk", 14},
		{"none", 14, "", 14},
	} {
		if dir, keep := localCopies(c.dir, data, c.keep); dir != c.want || keep != c.wantKeep {
			t.Errorf("-backup-dir %q -backup-keep %d: %q and %d, want %q and %d", c.dir, c.keep, dir, keep, c.want, c.wantKeep)
		}
	}
}
