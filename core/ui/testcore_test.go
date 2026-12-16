package ui

import (
	"context"
	"encoding/json"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/instance"
	"kedalio/protocol"
)

// startCore runs a real core on a new data folder, in this process, and connects to it the way the page's local mode
// does: as an MCP client of the stdio server (without the child process).
func startCore(t *testing.T) *Reader { return startCoreIn(t, "english") }

func startCoreIn(t *testing.T, language string) *Reader {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	inst, err := instance.Options{Data: t.TempDir(), Stdio: true, Language: language, Zone: "UTC", Version: "test"}.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ct, st := sdk.NewInMemoryTransports()
	done := make(chan struct{})
	go func() { inst.Serve(ctx, st); close(done) }()
	cs, err := newClient("test").Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &session{cs}
	t.Cleanup(func() { cs.Close(); cancel(); <-done; inst.Close() })

	write := func(path, body string) {
		t.Helper()
		zero := 0
		if _, err := s.Call(ctx, "memory_write", protocol.MemoryWrite{Op: "write", Path: path, Body: body, BaseRev: &zero}); err != nil {
			t.Fatalf("seed %s: %v", path, err)
		}
	}
	write("projects/garden.md", "# Garden\n\nThe beans go in May.\nSee [[projects/shed]] and [[nowhere]].\n<script>alert(1)</script>\n")
	write("projects/shed.md", "# Shed\n\nTools live here. Back to [[garden]].\n")
	r, err := NewReader(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }
