package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/db"
	"kedalio/core/identity"
	"kedalio/protocol"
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

// The graph shows a client nothing a read-scope client cannot already read page by page, so every local client may ask
// for it; a cloud client, the upkeep and the named tokens may not, at any scope. The activity log stays the owner's.
func TestGraphIsForLocalClientsOnly(t *testing.T) {
	r, cloud, local, up := cloudRig(t)
	scope := "read"
	r.srv.cfg.Scope = func(_ context.Context, token string) (string, error) {
		if token == testLocalToken {
			return scope, nil
		}
		return "full", nil
	}
	const refused = "is the owner's reading, not for this client"
	mustCall(t, r.session(t), "memory_list", map[string]any{"what": "graph"})
	for _, sc := range []string{"read", "inbox", "full"} {
		scope = sc
		if out, failed := call(t, local, "memory_list", map[string]any{"what": "graph"}); failed {
			t.Errorf("local %s: %v", sc, out)
		}
	}
	for who, s := range map[string]*sdk.ClientSession{"cloud": cloud, "upkeep": up} {
		out, failed := call(t, s, "memory_list", map[string]any{"what": "graph"})
		if !failed || !strings.Contains(toJSON(out), refused) {
			t.Errorf("%s: %v", who, out)
		}
	}
	// the composed policies of every scope, and the tokens' own
	upkeepCtx := context.WithValue(ctx, authorKey{}, upkeepAuthor)
	for who, c := range map[string]struct {
		ctx context.Context
		ok  bool
	}{
		"owner":        {ctx, true},
		"local read":   {context.WithValue(ctx, policyKey{}, composed[scopeKey{levelRead, false}]), true},
		"local inbox":  {context.WithValue(ctx, policyKey{}, composed[scopeKey{levelInbox, false}]), true},
		"cloud read":   {context.WithValue(ctx, policyKey{}, composed[scopeKey{levelRead, true}]), false},
		"cloud inbox":  {context.WithValue(ctx, policyKey{}, composed[scopeKey{levelInbox, true}]), false},
		"cloud full":   {context.WithValue(ctx, policyKey{}, composed[scopeKey{levelFull, true}]), false},
		"cloud token":  {context.WithValue(ctx, policyKey{}, cloudPolicy), false},
		"ingest token": {context.WithValue(ctx, policyKey{}, ingestPolicy), false},
		"upkeep":       {upkeepCtx, false},
		"other named":  {context.WithValue(ctx, policyKey{}, &policy{level: levelFull, who: "agent1"}), false},
	} {
		_, err := r.srv.listGraph(c.ctx, "", 0)
		if c.ok != (err == nil) || (err != nil && !strings.Contains(err.Error(), refused)) {
			t.Errorf("%s: %v", who, err)
		}
	}
}

// activity and unanswered stay the owner's own reading: no scope below full local, no cloud client.
func TestActivityStaysTheOwnersOnly(t *testing.T) {
	r, _, _, _ := cloudRig(t)
	for _, what := range []string{"activity", "unanswered"} {
		for who, p := range map[string]*policy{
			"local read":  composed[scopeKey{levelRead, false}],
			"local inbox": composed[scopeKey{levelInbox, false}],
			"cloud full":  composed[scopeKey{levelFull, true}],
			"ingest":      ingestPolicy,
		} {
			_, err := r.srv.listActivity(context.WithValue(ctx, policyKey{}, p), protocol.MemoryList{What: what})
			if err == nil || !strings.Contains(err.Error(), "is the owner's reading, not for this client") {
				t.Errorf("%s %s: %v", what, who, err)
			}
		}
		if _, err := r.srv.listActivity(context.WithValue(ctx, authorKey{}, upkeepAuthor), protocol.MemoryList{What: what}); err == nil {
			t.Errorf("%s upkeep accepted", what)
		}
	}
}

// TestGraphThroughTheRealOAuthPolicy serves the graph the way the core wires it: the real identity answers Verify, Client, Scope and
// Named, so the policy comes from oauthPolicy over ClientOf and ScopeOf, not from one built by hand.
func TestGraphThroughTheRealOAuthPolicy(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	idn, err := identity.New(ctx, d, identity.Options{PublicURL: "https://core.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	tk := identity.NewTokens(d)
	calendar, err := tk.CreateWith(ctx, "cal", "calendar", "titles")
	if err != nil {
		t.Fatal(err)
	}
	const claude = "https://claude.ai/api/mcp/auth_callback"
	now := time.Now().UTC().Format(time.RFC3339)
	addClient := func(id, scope, redirects string) {
		t.Helper()
		var sc any
		if scope != "" {
			sc = scope
		}
		if _, err := d.ExecContext(ctx, "insert into oauth_clients (id, name, redirects, scope, created) values (?, ?, ?, ?, ?)", id, id, redirects, sc, now); err != nil {
			t.Fatal(err)
		}
	}
	addToken := func(tok, client string) {
		t.Helper()
		h := sha256.Sum256([]byte(tok))
		if _, err := d.ExecContext(ctx, "insert into tokens (hash, kind, client, family, expires, created) values (?, 'access', ?, 'f', ?, ?)",
			base64.RawURLEncoding.EncodeToString(h[:]), client, time.Now().Add(time.Hour).UnixMilli(), now); err != nil {
			t.Fatal(err)
		}
	}
	addClient("loop-read", "read", `["http://localhost:4567/callback","http://127.0.0.1:9/cb"]`)
	addClient("loop-odd", "banana", `["http://localhost:4567/callback"]`)
	addClient("mixed", "full", `["http://localhost:4567/callback","`+claude+`"]`)
	addClient("known", "full", `["`+claude+`"]`)
	for _, c := range []string{"loop-read", "loop-odd", "mixed", "known"} {
		addToken("tok-"+c, c)
	}
	addToken("tok-orphan", "no-such-client") // a token whose client row is gone

	r := newRigWith(t, nil, func(c *Config) {
		c.Verify, c.Client, c.Scope, c.Named = idn.Verify, idn.Client, idn.ClientScope, tk.Lookup
	})
	for tok, ok := range map[string]bool{
		"tok-loop-read": true, "tok-loop-odd": true, "tok-mixed": false, "tok-known": false, "tok-orphan": false, testToken: true,
	} {
		s, err := r.connect(t, tok)
		if err != nil {
			t.Fatalf("%s: %v", tok, err)
		}
		t.Cleanup(func() { s.Close() })
		out, failed := call(t, s, "memory_list", map[string]any{"what": "graph"})
		if ok == failed {
			t.Errorf("%s: failed=%v %v", tok, failed, out)
		}
	}
	if s, err := r.connect(t, calendar); err == nil {
		s.Close()
		t.Error("a calendar token reached a tool")
	}
}
