package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func graphRig(t *testing.T) (*rig, *sdk.ClientSession) {
	t.Helper()
	r := newOpsRig(t)
	s := r.session(t)
	for p, body := range map[string]string{
		"notes/a.md": "# Alpha\n\nTOPSECRETWORDS [[b]] [[b]] [[c]] [[Ghost]]",
		"notes/b.md": "# Beta\n\n[[a]]",
		"notes/c.md": "# Gamma\n\nA sentence about gamma.",
		"other/d.md": "# Delta\n\n[[a]]",
	} {
		mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": p, "body": body, "base_rev": 0})
	}
	return r, s
}

func TestGraphShape(t *testing.T) {
	_, s := graphRig(t)
	res, failed := call(t, s, "memory_list", map[string]any{"what": "graph"})
	if failed {
		t.Fatalf("%v", res)
	}
	raw := toJSON(res)
	if strings.Contains(raw, "TOPSECRETWORDS") {
		t.Error("a page's text is in the answer")
	}
	var got struct {
		Nodes [][]any  `json:"nodes"`
		Links [][2]int `json:"links"`
		Total int      `json:"total"`
		More  bool     `json:"more"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.Total != 4 || got.More || len(got.Nodes) != 4 {
		t.Fatalf("%s", raw)
	}
	first := got.Nodes[0]
	if len(first) != 4 || first[0] != "notes/a.md" || first[1] != "Alpha" || len(first[2].(string)) != 10 || first[3].(float64) != 4 {
		t.Errorf("first node %v", first)
	}
	if want := [][2]int{{0, 1}, {0, 2}, {1, 0}, {3, 0}}; fmt.Sprint(got.Links) != fmt.Sprint(want) {
		t.Errorf("links %v", got.Links)
	}
}

func TestGraphLimitAndFolder(t *testing.T) {
	_, s := graphRig(t)
	got := mustCall(t, s, "memory_list", map[string]any{"what": "graph", "limit": 2})
	if got["more"] != true || got["total"].(float64) != 4 || len(got["nodes"].([]any)) != 2 {
		t.Errorf("%v", got)
	}
	got = mustCall(t, s, "memory_list", map[string]any{"what": "graph", "folder": "notes"})
	if got["total"].(float64) != 3 || len(got["links"].([]any)) != 3 {
		t.Errorf("%v", got)
	}
	// the schema caps limit at 1000 for every listing, graph included (without a limit it gives up to 5000)
	mustCall(t, s, "memory_list", map[string]any{"what": "graph", "limit": 1000})
	for _, what := range []string{"graph", "pages"} {
		if _, failed := call(t, s, "memory_list", map[string]any{"what": what, "limit": 5000}); !failed {
			t.Errorf("%s: limit 5000 accepted", what)
		}
	}
}

func TestGraphMasksASecretInATitle(t *testing.T) {
	r := newRig(t, swordfishMask)
	s := r.session(t)
	if _, err := r.store.Write(ctx, "notes/vault.md", "# The swordfish door\n\nText.\n", "test"); err != nil {
		t.Fatal(err)
	}
	res := mustCall(t, s, "memory_list", map[string]any{"what": "graph"})
	raw := toJSON(res)
	if strings.Contains(raw, "swordfish") || !strings.Contains(raw, "notes/vault.md") {
		t.Errorf("%s", raw)
	}
}

func TestGraphIsTheOwnersOnly(t *testing.T) {
	r, cloud, local, up := cloudRig(t)
	r.srv.cfg.Scope = func(_ context.Context, token string) (string, error) {
		if token == testLocalToken {
			return "read", nil
		}
		return "full", nil
	}
	mustCall(t, r.session(t), "memory_list", map[string]any{"what": "graph"})
	for who, s := range map[string]*sdk.ClientSession{"cloud": cloud, "local read scope": local, "upkeep": up} {
		out, failed := call(t, s, "memory_list", map[string]any{"what": "graph"})
		if !failed || !strings.Contains(toJSON(out), "is the owner's reading, not for this client") {
			t.Errorf("%s: %v", who, out)
		}
	}
	// a named token and the inbox scope carry a policy of their own
	for who, p := range map[string]*policy{"read": {level: levelRead}, "inbox": {level: levelInbox}, "named": {level: levelFull, who: "agent1"}} {
		if _, err := r.srv.listGraph(context.WithValue(ctx, policyKey{}, p), "", 0); err == nil || !strings.Contains(err.Error(), "is the owner's reading, not for this client") {
			t.Errorf("%s: %v", who, err)
		}
	}
}
