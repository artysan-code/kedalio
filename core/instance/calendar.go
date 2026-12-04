package instance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kedalio/core/feed"
	"kedalio/core/identity"
	"kedalio/core/tasks"
)

// calendarFeed serves GET /calendar/<token>.ics in front of next: the owner's open tasks with a due day as an
// iCalendar feed for a calendar app. The token in the path is a named token of policy calendar, looked up by its hash;
// an unknown, a revoked and a token of another policy all get the same 404. The core keeps no access log, and nothing
// here logs the path, which is the secret. A calendar app cannot send a header, hence the token in the URL (SECURITY.md).
func calendarFeed(next http.Handler, lookup func(ctx context.Context, token string) (string, bool),
	due func(ctx context.Context, from, to string) ([]tasks.Due, error), zone *time.Location,
	clientIP func(*http.Request) string, now func() time.Time) http.Handler {
	// a calendar provider polls from a few shared addresses, hours apart: this is room for them and a cap on a guesser
	limit := identity.NewBuckets(60, 2*time.Second)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, "/calendar/")
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex")
		h.Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if wait := limit.Take(clientIP(r), now()); wait > 0 {
			h.Set("Retry-After", strconv.Itoa(wait))
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		token, ok := strings.CutSuffix(rest, ".ics")
		var detail string
		if ok && len(token) <= 128 {
			detail, ok = lookup(r.Context(), token)
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		if !feed.ValidDetail(feed.Detail(detail)) {
			detail = string(feed.Private)
		}
		t := now()
		from, to := feed.Window(t, zone)
		rows, err := due(r.Context(), from, to)
		if err != nil {
			http.Error(w, "the feed could not be made", http.StatusInternalServerError)
			return
		}
		items := make([]feed.Item, len(rows))
		for i, d := range rows {
			items[i] = feed.Item{ID: d.ID, Title: d.Title, Due: d.Day, Time: d.Time}
		}
		body := feed.Render(items, feed.Detail(detail), t, zone)
		sum := sha256.Sum256(body)
		etag := `"` + hex.EncodeToString(sum[:16]) + `"`
		h.Set("Cache-Control", "private, max-age=900")
		h.Set("ETag", etag)
		if matches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		h.Set("Content-Type", "text/calendar; charset=utf-8")
		h.Set("Content-Length", strconv.Itoa(len(body)))
		if r.Method == http.MethodGet {
			_, _ = w.Write(body)
		}
	})
}

// matches is whether an If-None-Match header names etag (weak or strong) or is *.
func matches(header, etag string) bool {
	for _, c := range strings.Split(header, ",") {
		c = strings.TrimPrefix(strings.TrimSpace(c), "W/")
		if c == "*" || c == etag {
			return true
		}
	}
	return false
}
