package mcp

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// A call that panics fails alone: the client is answered, the server goes on, and the log says where, not what was read.
func TestACallThatPanicsFailsAlone(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)
	r := newRig(t, nil)
	for _, c := range []struct {
		what  string
		value func()
		says  string
	}{
		{"a slice out of its bounds", func() { s := "ab"; n := len(s) + 1; _ = s[n:] }, "out of range"},
		{"a value that quotes the memory", func() { panic("Alice's number is 333") }, "string"},
	} {
		log.Reset()
		h := r.srv.handler(&tool{name: "memory_write", run: func(context.Context, []byte) (any, error) { c.value(); return nil, nil }})
		res, err := h(context.Background(), &sdk.CallToolRequest{Params: &sdk.CallToolParamsRaw{Name: "memory_write"}})
		if err != nil || res == nil || !res.IsError {
			t.Fatalf("%s: %v %v", c.what, res, err)
		}
		if got := log.String(); !strings.Contains(got, c.says) || strings.Contains(got, "Alice") {
			t.Errorf("%s: the log says %s", c.what, got)
		}
	}
	// a text that brings the write down (or did: the memory may take it by now) costs that call and not the next one
	client := r.session(t)
	call(t, client, "memory_write", map[string]any{"op": "write", "path": "notes/x.md", "base_rev": 0,
		"body": "# X\n\nA page that is of use to the test.\n\n## Empty \n\n## After\n\nText.\n"})
	if out := mustCall(t, client, "tasks_brief", map[string]any{}); out["errors"] != nil {
		t.Errorf("the server did not go on: %v", out)
	}
}
