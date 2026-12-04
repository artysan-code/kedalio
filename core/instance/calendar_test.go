package instance

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kedalio/core/identity"
	"kedalio/core/memory"
)

type calendarEnv struct {
	srv   *httptest.Server
	db    *sql.DB
	store *memory.Store
	tk    *identity.Tokens
	ctx   context.Context
}

func newCalendarEnv(t *testing.T) calendarEnv {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	inst, err := testOptions(t.TempDir()).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop(); inst.Close() })
	srv := httptest.NewServer(inst.Handler)
	t.Cleanup(srv.Close)
	return calendarEnv{srv, inst.DB, inst.store, identity.NewTokens(inst.DB), ctx}
}

// addTask writes a task page, as the feed reads tasks from the pages and not from the index alone. extra is front
// matter lines, e.g. `owner: "bob"` (assigned to bob).
func (e calendarEnv) addTask(t *testing.T, id, title, status, due, at string, extra ...string) {
	t.Helper()
	fm := fmt.Sprintf("id: %q\ntitle: %q\nstatus: %q\ndue: %q\n", id, title, status, due)
	if at != "" {
		fm += fmt.Sprintf("time: %q\n", at)
	}
	for _, l := range extra {
		fm += l + "\n"
	}
	body := "---\n" + fm + "created: \"2026-10-01T08:00:00.000Z\"\nupdated: \"2026-10-02T08:00:00.000Z\"\n---\n\n# Task\n\nNotes.\n"
	if _, err := e.store.Write(e.ctx, "tasks/"+id+".md", body, "t"); err != nil {
		t.Fatal(err)
	}
}

func (e calendarEnv) get(t *testing.T, path string, hdr ...string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, e.srv.URL+path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

func day(offset int) string { return time.Now().AddDate(0, 0, offset).Format(time.DateOnly) }

func TestCalendarFeedWindowDetailAndHostileTitles(t *testing.T) {
	e := newCalendarEnv(t)
	e.addTask(t, "t-in", "Visit, the; dentist", "todo", day(3), "")
	e.addTask(t, "t-timed", "Timed", "doing", day(4), "09:30")
	e.addTask(t, "t-old", "too old", "todo", day(-15), "")
	e.addTask(t, "t-edge-old", "edge old", "todo", day(-14), "")
	e.addTask(t, "t-far", "too far", "todo", day(366), "")
	e.addTask(t, "t-edge-far", "edge far", "waiting", day(365), "")
	e.addTask(t, "t-done", "finished", "done", day(3), "")
	e.addTask(t, "t-evil", "x\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nEND:VALARM", "todo", day(5), "")
	e.addTask(t, "t-other", "not mine", "todo", day(3), "", `owner: "bob"`)
	e.addTask(t, "t-waits", "waits on bob", "waiting", day(3), "", `owner: "bob"`)

	priv, err := e.tk.CreateWith(e.ctx, "phone", "calendar", "private")
	if err != nil {
		t.Fatal(err)
	}
	code, body, hdr := e.get(t, "/calendar/"+priv+".ics")
	if code != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "text/calendar") || hdr.Get("Cache-Control") != "private, max-age=900" {
		t.Fatalf("private feed: %d %v", code, hdr)
	}
	for _, id := range []string{"UID:t-in@", "UID:t-timed@", "UID:t-edge-old@", "UID:t-edge-far@", "UID:t-evil@"} {
		if !strings.Contains(body, id) {
			t.Errorf("missing %s in\n%s", id, body)
		}
	}
	for _, id := range []string{"t-old@", "t-far@", "t-done@", "t-other@", "t-waits@"} {
		if strings.Contains(body, id) {
			t.Errorf("%s must be outside the window or the owner's open tasks", id)
		}
	}
	for _, leak := range []string{"dentist", "Timed", "VALARM", "ACTION"} {
		if strings.Contains(body, leak) {
			t.Errorf("a private feed says %q:\n%s", leak, body)
		}
	}
	if !strings.Contains(body, "SUMMARY:Task due\r\n") {
		t.Errorf("no generic summary:\n%s", body)
	}

	titled, err := e.tk.CreateWith(e.ctx, "tablet", "calendar", "titles")
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ = e.get(t, "/calendar/"+titled+".ics")
	if !strings.Contains(body, `SUMMARY:Visit\, the\; dentist`) {
		t.Errorf("titles feed:\n%s", body)
	}
	for _, l := range strings.Split(body, "\r\n") {
		if strings.HasPrefix(l, "BEGIN:VALARM") || strings.HasPrefix(l, "ACTION") {
			t.Errorf("injected line %q", l)
		}
	}
}

func TestCalendarFeedETagAnd304(t *testing.T) {
	e := newCalendarEnv(t)
	e.addTask(t, "t-1", "x", "todo", day(1), "")
	tok, _ := e.tk.CreateWith(e.ctx, "phone", "calendar", "")
	code, _, hdr := e.get(t, "/calendar/"+tok+".ics")
	etag := hdr.Get("ETag")
	if code != 200 || etag == "" {
		t.Fatalf("%d etag %q", code, etag)
	}
	if code, body, _ := e.get(t, "/calendar/"+tok+".ics", "If-None-Match", etag); code != 304 || body != "" {
		t.Errorf("same etag: %d %q", code, body)
	}
	e.addTask(t, "t-2", "y", "todo", day(2), "")
	if code, _, h := e.get(t, "/calendar/"+tok+".ics", "If-None-Match", etag); code != 200 || h.Get("ETag") == etag {
		t.Errorf("changed feed: %d", code)
	}
}

func TestCalendarFeedRefusesWhatIsNotALiveCalendarToken(t *testing.T) {
	e := newCalendarEnv(t)
	live, _ := e.tk.CreateWith(e.ctx, "phone", "calendar", "")
	gone, _ := e.tk.CreateWith(e.ctx, "old", "calendar", "")
	cloud, _ := e.tk.Create(e.ctx, "agent", "cloud")
	if err := e.tk.Revoke(e.ctx, "old"); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := e.get(t, "/calendar/"+live+".ics"); code != 200 {
		t.Fatalf("live: %d", code)
	}
	var bodies []string
	for name, path := range map[string]string{"revoked": gone, "a cloud kdl_ token": cloud, "unknown": "kdl_nope", "not a token": "x", "owner token": "t"} {
		code, body, _ := e.get(t, "/calendar/"+path+".ics")
		if code != 404 {
			t.Errorf("%s: %d", name, code)
		}
		bodies = append(bodies, body)
	}
	for _, b := range bodies[1:] {
		if b != bodies[0] {
			t.Errorf("refusals differ: %q vs %q", b, bodies[0])
		}
	}
	if code, _, _ := e.get(t, "/calendar/"+live); code != 404 {
		t.Errorf("without .ics: %d", code)
	}
}

func TestCalendarTokenIsRefusedOnMCP(t *testing.T) {
	e := newCalendarEnv(t)
	tok, _ := e.tk.CreateWith(e.ctx, "phone", "calendar", "titles")
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("content-type", "application/json")
	req.Header.Set("accept", "application/json, text/event-stream")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("a calendar token on /mcp: %d, want 401", res.StatusCode)
	}
}

func TestCalendarFeedIsRateLimitedPerAddress(t *testing.T) {
	e := newCalendarEnv(t)
	var last int
	for i := 0; i < 70; i++ {
		last, _, _ = e.get(t, "/calendar/kdl_guess.ics")
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("after 70 requests: %d, want 429", last)
	}
}
