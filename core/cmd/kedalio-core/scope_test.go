package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestApproveWithAScopeNarrowsTheClientAndTheListShowsIt(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	code, a := pendingApproval(t, dir, "Claude Code", "http://127.0.0.1:43210/callback")
	ctx := context.Background()

	if _, err := approveWith(dir, "", false, "-yes", "-scope", "root", code); err == nil || !strings.Contains(err.Error(), "read, inbox or full") {
		t.Fatalf("an unknown scope: %v", err)
	}
	if v, _ := a.ShowApproval(ctx, code); v.State != "pending" {
		t.Fatalf("a refused scope decided the request: %v", v.State)
	}
	out, err := approveWith(dir, "", false, "-yes", "-scope", "inbox", code)
	if err != nil || !strings.Contains(out, "scope inbox") {
		t.Fatalf("approve: %q %v", out, err)
	}
	var list bytes.Buffer
	if err := runClients(ctx, []string{"-data", dir, "list"}, &list); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(list.String(), "SCOPE") || !strings.Contains(list.String(), "inbox") {
		t.Errorf("the list does not show the scope:\n%s", list.String())
	}
}

func TestApproveWithoutAScopeIsFullAsBefore(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	code, _ := pendingApproval(t, dir, "Claude Code", "http://127.0.0.1:43210/callback")
	if out, err := approveWith(dir, "", false, "-yes", code); err != nil || !strings.Contains(out, "scope full") {
		t.Fatalf("approve: %q %v", out, err)
	}
	var list bytes.Buffer
	if err := runClients(context.Background(), []string{"-data", dir, "list"}, &list); err != nil || !strings.Contains(list.String(), "full") {
		t.Errorf("the list: %v\n%s", err, list.String())
	}
}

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
