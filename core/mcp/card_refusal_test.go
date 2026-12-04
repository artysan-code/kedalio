package mcp

import (
	"strings"
	"testing"
)

func cardProblem(t *testing.T, out map[string]any) (problem, fix string) {
	t.Helper()
	is := out["errors"].([]any)[0].(map[string]any)
	return is["problem"].(string), is["fix"].(string)
}

func TestCardStaleBaseReturnsTheCurrentRevAndText(t *testing.T) {
	s := newRig(t, nil).session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "work/site", "body": "# Site\n\nWhere we were: zebra.\n", "base_rev": 0})
	out, failed := call(t, s, "memory_write", map[string]any{"op": "write", "card": "work/site", "body": "# Site\n\nOther.\n", "base_rev": 0})
	if !failed {
		t.Fatalf("stale card = %v", out)
	}
	problem, fix := cardProblem(t, out)
	if !strings.Contains(problem, "now rev 1") || !strings.Contains(fix, "base_rev 1") || !strings.Contains(fix, "Where we were: zebra.") {
		t.Errorf("problem = %q, fix = %q", problem, fix)
	}
}

func TestCardOverTheLimitSaysWhatToCut(t *testing.T) {
	s := newRig(t, nil).session(t)
	words := func(n int) string { return strings.TrimSpace(strings.Repeat("w ", n)) }
	body := "# Site\n\n## Last time\n\n" + words(100) + "\n\n## Next\n\n" + words(40) + "\n\n## Urgent\n\n" + words(10) + "\n\n## Memory\n\n" + words(20) + "\n"
	out, failed := call(t, s, "memory_write", map[string]any{"op": "write", "card": "work/site", "body": body, "base_rev": 0})
	if !failed {
		t.Fatalf("long card = %v", out)
	}
	problem, fix := cardProblem(t, out)
	// 1 (title) + 2+100 + 1+40 + 1+10 + 1+20 = 176 words
	for _, want := range []string{"176 words", "cut at least 26", "Last time 102", "Next 41", "Urgent 11", "Memory 21"} {
		if !strings.Contains(problem+" "+fix, want) {
			t.Errorf("missing %q in problem = %q, fix = %q", want, problem, fix)
		}
	}
}
