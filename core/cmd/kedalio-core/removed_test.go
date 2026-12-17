package main

import (
	"strings"
	"testing"
)

func TestRemovedCommandNamesWhatToUseInstead(t *testing.T) {
	msg, ok := removedCommand("ui")
	if !ok || !strings.Contains(msg, "browse") {
		t.Fatalf("ui: got %q, %v", msg, ok)
	}
	for _, name := range []string{"browse", "stdio", "export", ""} {
		if _, ok := removedCommand(name); ok {
			t.Errorf("%q is not a removed command", name)
		}
	}
}
