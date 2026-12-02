package instance

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"kedalio/core/offsite"
	"kedalio/core/offsite/fakes3"
)

func TestOffsiteHealthIsOkOnlyWithARecentCopyOnTheStore(t *testing.T) {
	now := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	const every = 24 * time.Hour
	cases := []struct {
		name string
		st   offsite.State
		want string
	}{
		{"not tried yet", offsite.State{}, "waiting"},
		{"keys work, the store has no copy", offsite.State{LastOK: now}, "stale"},
		{"keys work, the newest copy is old", offsite.State{LastOK: now, NewestCopy: now.Add(-2*every - time.Minute)}, "stale"},
		{"a recent copy", offsite.State{LastOK: now, NewestCopy: now.Add(-every)}, "ok"},
		{"the store refuses", offsite.State{LastOK: now, NewestCopy: now, FailingSince: now}, "failing"},
	}
	for _, c := range cases {
		if got := offsiteHealth(c.st, every, now)["offsite_backup"]; got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

// The owner's token gets the version with or without an offsite store; anyone else gets the plain «ok» and no version.
func TestHealthShowsTheVersionOnlyToTheOwnerToken(t *testing.T) {
	for _, withStore := range []bool{false, true} {
		o := testOptions(t.TempDir())
		o.Version = "9.9.9"
		o.BackupDir = t.TempDir()
		if withStore {
			store := fakes3.New(t)
			o.Offsite = OffsiteOptions{Endpoint: store.URL, Bucket: fakes3.Bucket, Region: fakes3.Region, Keep: 2,
				AccessKey: fakes3.Access, SecretKey: "a-secret-value"}
		}
		ctx, stop := context.WithCancel(context.Background())
		inst, err := o.Start(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer inst.Close()
		defer stop()
		get := func(auth string) map[string]string {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/health", nil)
			if auth != "" {
				req.Header.Set("Authorization", auth)
			}
			inst.Handler.ServeHTTP(rec, req)
			var got map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err, rec.Body.String())
			}
			return got
		}
		if got := get("Bearer " + o.Token); got["version"] != "9.9.9" || got["status"] != "ok" || (got["offsite_backup"] != "") != withStore {
			t.Fatalf("owner, store %v: %v", withStore, got)
		}
		for _, auth := range []string{"", "Bearer wrong"} {
			if got := get(auth); len(got) != 1 || got["status"] != "ok" {
				t.Fatalf("store %v, auth %q: %v", withStore, auth, got)
			}
		}
	}
}
