package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"kedalio/core/memory"
)

func TestStatsAndAuditPrintNumbersAndPathsOfAMadeUpMemory(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	d, err := openData(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := memory.New(d, nil)
	for path, body := range map[string]string{
		"notes/hub.md":  "# Hub\n\nThe hub, with [[notes/gone]] in it and a PRIVATEWORDS marker.",
		"notes/list.md": "# List\n\n- starts with a list\n",
	} {
		if _, err := s.Write(context.Background(), path, body, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	d.Close()

	var out bytes.Buffer
	if err := runStats(context.Background(), []string{"-data", dir}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"pages: 7,", "notes", "largest pages:", "growth"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("stats lacks %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	if err := runAudit(context.Background(), []string{"-data", dir}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"broken_links: 1\n  notes/hub.md: notes/gone\n", "no_opening: 1\n  notes/list.md\n", "empty_collections: 0\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("audit lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "PRIVATEWORDS") {
		t.Error("a page's text is in the audit")
	}

	out.Reset()
	if err := runAudit(context.Background(), []string{"-data", dir, "-json", "-cap", "1"}, &out); err != nil {
		t.Fatal(err)
	}
	var found []memory.Finding
	if err := json.Unmarshal(out.Bytes(), &found); err != nil || len(found) != len(memory.Audits) {
		t.Fatalf("json: %v, %d findings", err, len(found))
	}
}

func TestStatsAndAuditRefuseAStrayArgument(t *testing.T) {
	if err := runStats(context.Background(), []string{"extra"}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("stats: %v", err)
	}
	if err := runAudit(context.Background(), []string{"-cap", "0"}, &bytes.Buffer{}); err == nil {
		t.Error("audit accepted -cap 0")
	}
}
