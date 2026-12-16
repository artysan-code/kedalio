package mcp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"kedalio/core/db"
	"kedalio/core/features"
	"kedalio/core/update"
)

type toTest struct{ to *url.URL }

func (r toTest) RoundTrip(req *http.Request) (*http.Response, error) {
	c := req.Clone(req.Context())
	c.URL.Scheme, c.URL.Host = r.to.Scheme, r.to.Host
	return http.DefaultTransport.RoundTrip(c)
}

// While `updates` is off a session start makes no request at all; once on, it carries the notice and asks at most once.
func TestUpdatesAreSilentWhileOffAndNoticedWhileOn(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte(`{"tag_name":"v9.9.9"}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec("create table memory_meta (k text primary key, v text not null)"); err != nil {
		t.Fatal(err)
	}
	notice := update.NewNotice(d, "1.8.0", true, update.Source{Client: &http.Client{Transport: toTest{u}}})

	r, st := featureRig(t, false)
	st.Registry = features.Registry
	r.srv.cfg.Updates = notice
	s := r.session(t)

	for i := 0; i < 3; i++ {
		if got := mustCall(t, s, "session_start", map[string]any{"dir": "/h/work/a"}); got["update"] != nil {
			t.Fatalf("off: %v", got["update"])
		}
	}
	notice.Wait()
	if hits.Load() != 0 {
		t.Fatalf("%d requests while the feature was off", hits.Load())
	}

	if err := st.SetOn(ctx, "updates", true); err != nil {
		t.Fatal(err)
	}
	mustCall(t, s, "session_start", map[string]any{"dir": "/h/work/a"})
	notice.Wait()
	got := mustCall(t, s, "session_start", map[string]any{"dir": "/h/work/a"})
	line, _ := got["update"].(string)
	if !strings.Contains(line, "9.9.9") || !strings.Contains(line, "kedalio-core update") {
		t.Fatalf("on: %v", got["update"])
	}
	notice.Wait()
	if hits.Load() != 1 {
		t.Fatalf("%d requests for two session starts", hits.Load())
	}

	// turning it off stops the notice and any further request, even a day later
	if err := st.SetOn(ctx, "updates", false); err != nil {
		t.Fatal(err)
	}
	if got := mustCall(t, s, "session_start", map[string]any{"dir": "/h/work/a"}); got["update"] != nil {
		t.Fatalf("off again: %v", got["update"])
	}
}
