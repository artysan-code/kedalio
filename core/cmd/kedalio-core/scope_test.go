package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestClientsScopeChangesAClientAndRefusesWhatIsNotAScope(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	seedClients(t, dir)
	ctx := context.Background()
	var out bytes.Buffer
	if err := runClients(ctx, []string{"-data", dir, "scope", "cid2", "read"}, &out); err != nil || !strings.Contains(out.String(), "cid2 now has scope read") {
		t.Fatalf("scope: %q %v", out.String(), err)
	}
	out.Reset()
	if err := runClients(ctx, []string{"-data", dir, "list"}, &out); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "cid2") && !strings.Contains(line, "read") {
			t.Errorf("cid2 is not read in the list: %s", line)
		}
		if strings.HasPrefix(line, "cid1") && !strings.Contains(line, "full") {
			t.Errorf("cid1 changed with it: %s", line)
		}
	}
	for _, args := range [][]string{{"scope", "cid2", "root"}, {"scope", "nobody", "read"}, {"scope", "cid2"}, {"scope"}} {
		if err := runClients(ctx, append([]string{"-data", dir}, args...), &out); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
}
