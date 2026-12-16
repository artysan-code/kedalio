package mcp

import (
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"strings"
	"testing"
)

func TestMemoryReadAuthors(t *testing.T) {
	_, cloud, local, up := cloudRig(t)
	body := "# Espresso\n\nThe grinder is a Eureka Mignon Specialita with a long name for its first words to be cut short\nno sugar\n"
	mustCall(t, local, "memory_write", map[string]any{"op": "write", "path": "notes/espresso.md", "body": body})
	mustCall(t, local, "memory_write", map[string]any{"op": "edit", "path": "notes/espresso.md", "find": "no sugar", "replace": "one sugar"})

	out := mustCall(t, local, "memory_read", map[string]any{"path": "notes/espresso.md", "authors": true})
	runs, _ := out["authors"].([]any)
	if len(runs) != 2 {
		t.Fatalf("runs = %v", out)
	}
	first := runs[0].(map[string]any)
	if first["lines"] != float64(2) || first["by"] != "owner" || first["rev"] != float64(1) || !strings.HasSuffix(first["text"].(string), "…") && first["text"] != "# Espresso" {
		t.Errorf("first run = %v", first)
	}
	if last := runs[1].(map[string]any); last["text"] != "one sugar" || last["rev"] != float64(2) {
		t.Errorf("last run = %v", last)
	}
	if out["revisions_compared"] != float64(2) || out["note"] != nil {
		t.Errorf("answer = %v", out)
	}
	if cut := mustCall(t, local, "memory_read", map[string]any{"path": "notes/espresso.md", "authors": true, "max_chars": 10}); cut["truncated"] == nil {
		t.Errorf("max_chars did not cut: %v", cut)
	}
	// who may read the history may ask: a cloud client and the upkeep
	for name, s := range map[string]*sdk.ClientSession{"cloud": cloud, "upkeep": up} {
		if got := mustCall(t, s, "memory_read", map[string]any{"path": "notes/espresso.md", "authors": true}); got["authors"] == nil {
			t.Errorf("%s: %v", name, got)
		}
	}
	if _, failed := call(t, local, "memory_read", map[string]any{"path": "notes/none.md", "authors": true}); !failed {
		t.Error("a page that is not there has authors")
	}
}
