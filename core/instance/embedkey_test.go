package instance

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestMemoryWriteHoldingTheEmbeddingsKeyIsRefused(t *testing.T) {
	const key = "aaaa-bbbb-aaaa-bbbb"
	r := newStdioRig(t, Options{Data: t.TempDir(), Language: "English", BackupEvery: time.Hour, BackupKeep: 3, EmbedAPIKey: key})
	r.call(t, 1, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "test", "version": "0"}})
	if _, err := r.in.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n")); err != nil {
		t.Fatal(err)
	}
	res := r.call(t, 2, "tools/call", map[string]any{"name": "memory_write", "arguments": map[string]any{
		"op": "write", "path": "notes/embed.md", "body": "# Embeddings\n\nThe endpoint wants " + key + " here.\n", "base_rev": 0}})
	b, _ := json.Marshal(res)
	if !strings.Contains(string(b), `refused\":true`) {
		t.Errorf("a write holding the embeddings key was kept: %s", b)
	}
	if strings.Contains(string(b), key) {
		t.Errorf("the refusal repeats the key: %s", b)
	}
}
