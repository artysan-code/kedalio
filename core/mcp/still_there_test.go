package mcp

import (
	"strings"
	"testing"
)

// «Delete it everywhere» was answered with «done» while the old version could still be read: what takes something out says
// so, and how the owner takes it out for good.
func TestWhatIsTakenOutSaysThatOldVersionsStay(t *testing.T) {
	r := newRigWith(t, nil, func(c *Config) { c.Forget = "kedalio-core forget" })
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "people/marta.md", "body": "# Marta\n\nA friend.\n\n- Takes the train.\n- Is on a cure.\n"})
	told := func(out map[string]any) bool {
		say, _ := out["still_there"].(string)
		return strings.Contains(say, "old versions") && strings.HasSuffix(say, "kedalio-core forget")
	}
	if out := mustCall(t, s, "memory_write", map[string]any{"op": "edit", "path": "people/marta.md", "find": "Takes the train", "replace": "Takes the bus"}); out["still_there"] != nil {
		t.Errorf("a correction is no removal: %v", out)
	}
	if out := mustCall(t, s, "memory_write", map[string]any{"op": "edit", "path": "people/marta.md", "find": "- Is on a cure.\n", "replace": ""}); !told(out) {
		t.Errorf("a line taken out: %v", out)
	}
	if out := mustCall(t, s, "memory_delete", map[string]any{"what": "page", "path": "people/marta.md"}); !told(out) {
		t.Errorf("a page removed: %v", out)
	}
}
