package mcp

import (
	"fmt"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMemoryListStatsCountsAndLightAuditsWithPathsOnly(t *testing.T) {
	r := newRig(t, nil)
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/hub.md", "body": "# Hub\n\nThe hub, with [[notes/gone]] and a SECRETBODYMARK inside.\n"})
	// a page of the upkeep's, with no opening sentence: the second is a heavy audit, left to the terminal
	if _, err := r.store.Write(ctx, "notes/list.md", "# List\n\n- starts with a list\n", "upkeep"); err != nil {
		t.Fatal(err)
	}
	mustCall(t, s, "memory_sources", map[string]any{"op": "save", "name": "Empty Shelf"})

	start := time.Now()
	got := mustCall(t, s, "memory_list", map[string]any{"what": "stats"})
	t.Logf("memory_list what=stats took %v", time.Since(start))
	st := got["stats"].(map[string]any)
	if st["pages"] != float64(3) || st["database_bytes"].(float64) <= 0 || len(st["weeks"].([]any)) != 6 {
		t.Fatalf("stats %v", st)
	}
	if areas := st["areas"].([]any); areas[0].(map[string]any)["area"] != "notes" {
		t.Fatalf("areas %v", areas)
	}
	found := map[string][]any{}
	for _, a := range got["audits"].([]any) {
		m := a.(map[string]any)
		found[m["name"].(string)] = m["paths"].([]any)
	}
	if p := found["not_by_owner"]; len(p) != 1 || p[0] != "notes/list.md" {
		t.Errorf("not_by_owner %v in %v", p, got)
	}
	if p := found["broken_links"]; len(p) != 1 || p[0] != "notes/hub.md: notes/gone" {
		t.Errorf("broken_links %v", p)
	}
	if p := found["empty_collections"]; len(p) != 1 || p[0] != "Empty Shelf" {
		t.Errorf("empty_collections %v", p)
	}
	// the audits that read every page are named as left to the terminal, and not run
	if left := strings.Join(toStrings(got["left_to_cli"].([]any)), ","); left != "too_long,no_opening,uncited_documents" {
		t.Errorf("left_to_cli %q", left)
	}
	if _, ran := found["no_opening"]; ran || strings.Contains(strings.Join(toStrings(got["clean"].([]any)), ","), "no_opening") {
		t.Errorf("no_opening ran for a client: %v", got)
	}
	if strings.Contains(fmt.Sprint(got), "SECRETBODYMARK") {
		t.Errorf("a page's text is in the answer")
	}
}

// what=stats is open to every client that may read: none of them gets a page's text, whatever it is signed in as.
func TestStatsHoldsNoPageTextForACloudClientOrANamedToken(t *testing.T) {
	_, cloud, local, _ := cloudRig(t)
	mustCall(t, local, "memory_write", map[string]any{"op": "write", "path": "notes/hub.md", "body": "# Hub\n\nThe hub, with [[notes/gone]] and a CLOUDMARK inside.\n"})
	mustCall(t, local, "memory_sources", map[string]any{"op": "save", "name": "Empty Shelf"})
	named, _ := namedRig(t)
	if _, err := named.store.Write(ctx, "notes/hub.md", "# Hub\n\nThe hub, with [[notes/gone]] and a CLOUDMARK inside.\n", "owner"); err != nil {
		t.Fatal(err)
	}
	ns, err := named.connect(t, testNamed)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ns.Close() })
	for name, s := range map[string]*sdk.ClientSession{"cloud client": cloud, "named token": ns} {
		got := mustCall(t, s, "memory_list", map[string]any{"what": "stats"})
		if got["stats"].(map[string]any)["pages"].(float64) < 1 {
			t.Errorf("%s: stats %v", name, got["stats"])
		}
		if strings.Contains(fmt.Sprint(got), "CLOUDMARK") {
			t.Errorf("%s: a page's text is in the answer: %v", name, got)
		}
		if got["left_to_cli"] == nil {
			t.Errorf("%s: no left_to_cli: %v", name, got)
		}
	}
}

func toStrings(in []any) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i], _ = v.(string)
	}
	return out
}
