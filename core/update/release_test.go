package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var ctx = context.Background()

func latestServer(t *testing.T, body string) Source {
	src, _ := fakeSource(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(body))
	}))
	return src
}

func TestLatest(t *testing.T) {
	v, err := latestServer(t, `{"tag_name":"v1.8.0","name":"x"}`).Latest(ctx)
	if err != nil || v.String() != "1.8.0" {
		t.Fatalf("%v %v", v, err)
	}
	for _, bad := range []string{`{"tag_name":"v1.8.0-rc.1"}`, `{"tag_name":"latest"}`, `{"tag_name":"v1.8.0\n; echo"}`, `{}`, `not json`, `{"tag_name":"v99999999.0.0"}`} {
		if v, err := latestServer(t, bad).Latest(ctx); err == nil {
			t.Errorf("%s was accepted as %v", bad, v)
		}
	}
}

func TestLatestSendsNothingAboutTheInstall(t *testing.T) {
	var got http.Header
	var path string
	src, _ := fakeSource(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, path = r.Header.Clone(), r.URL.RequestURI()
		w.Write([]byte(`{"tag_name":"v1.8.0"}`))
	}))
	if _, err := src.Latest(ctx); err != nil {
		t.Fatal(err)
	}
	if got.Get("User-Agent") != "kedalio-update" || got.Get("Authorization") != "" || got.Get("Cookie") != "" || path != "/repos/artysan-code/kedalio/releases/latest" {
		t.Errorf("headers %v path %s", got, path)
	}
}

func TestLatestRefusesHTTPAndOversizeAndErrors(t *testing.T) {
	if _, err := (Source{}).get(ctx, "http://example.com/x", 10); err == nil {
		t.Error("http was allowed")
	}
	big, _ := fakeSource(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("a", maxAPIBody+10)))
	}))
	if _, err := big.Latest(ctx); err == nil {
		t.Error("an oversize answer was read")
	}
	down, _ := fakeSource(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", http.StatusServiceUnavailable) }))
	if _, err := down.Latest(ctx); err == nil {
		t.Error("a 503 was taken as an answer")
	}
}

func TestDefaultClientRefusesARedirectToHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.com/x", http.StatusFound)
	}))
	defer srv.Close()
	// the default client's rule, applied to a request that arrives over http: the redirect target is not https
	c := Source{}.client()
	req, _ := http.NewRequest("GET", "http://example.com/x", nil)
	if err := c.CheckRedirect(req, nil); err == nil {
		t.Error("a redirect to http was allowed")
	}
}
