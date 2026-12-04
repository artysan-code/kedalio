package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestTokensCreateCalendarPrintsTheFeedURLOnceAndDefaultsToPrivate(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	ctx := context.Background()

	var out bytes.Buffer
	if err := runTokens(ctx, []string{"-data", dir, "create", "phone", "-policy", "calendar", "-public-url", "https://core.example.com/"}, &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	url := lines[len(lines)-1]
	if !strings.HasPrefix(url, "https://core.example.com/calendar/kdl_") || !strings.HasSuffix(url, ".ics") ||
		!strings.Contains(out.String(), "detail private") || !strings.Contains(out.String(), "will not be shown again") {
		t.Fatalf("output %q", out.String())
	}
	token := strings.TrimSuffix(strings.TrimPrefix(url, "https://core.example.com/calendar/"), ".ics")

	out.Reset()
	if err := runTokens(ctx, []string{"-data", dir, "create", "tablet", "-policy", "calendar", "-detail", "titles"}, &out); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runTokens(ctx, []string{"-data", dir, "list"}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), token) || strings.Contains(out.String(), "kdl_") || !strings.Contains(out.String(), "titles") || !strings.Contains(out.String(), "private") {
		t.Errorf("list: %s", out.String())
	}

	for _, bad := range [][]string{
		{"create", "x1", "-policy", "calendar", "-detail", "everything"},
		{"create", "x2", "-policy", "cloud", "-detail", "titles"},
	} {
		if err := runTokens(ctx, append([]string{"-data", dir}, bad...), &out); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}
