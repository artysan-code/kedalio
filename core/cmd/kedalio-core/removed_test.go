package main

import (
	"strings"
	"testing"
)

func TestRemovedCommandNamesWhatToUseInstead(t *testing.T) {
	msg, ok := removedCommand("ui")
	if !ok || !strings.Contains(msg, "assistant") {
		t.Fatalf("ui: got %q, %v", msg, ok)
	}
	for _, name := range []string{"stdio", "export", ""} {
		if _, ok := removedCommand(name); ok {
			t.Errorf("%q is not a removed command", name)
		}
	}
}
