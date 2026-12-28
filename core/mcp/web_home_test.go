package mcp

import (
	"context"
	"fmt"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/features"
	"kedalio/core/memory"
)

// A client signed in from the web (claude.ai, ChatGPT) with scope full is the owner: the same tools and calls as a
// client on their computer. Only its signature says where it came from.

func TestARemoteClientAtFullIsTheOwner(t *testing.T) {
	r, web, local, _ := cloudRig(t)
	if a, b := goldenList(t, web), goldenList(t, local); string(a) != string(b) {
		t.Errorf("the web's tool list is not the computer's:\n%s", a)
	}
	if got, want := web.InitializeResult().Instructions, local.InitializeResult().Instructions; got != want {
		t.Errorf("the web is told something else: %q", got)
	}
	if _, err := r.store.Write(ctx, "notes/tea.md", teaPage, "owner"); err != nil {
		t.Fatal(err)
	}
	mustCall(t, web, "memory_write", map[string]any{"op": "edit", "path": "notes/tea.md", "find": "green", "replace": "black"})
	mustCall(t, web, "memory_write", map[string]any{"op": "write", "path": "me/about-me.md", "base_rev": 0, "body": "# Alice\n\nAlice keeps bees.\n"})
	mustCall(t, web, "memory_write", map[string]any{"op": "write", "card": "work/venus", "base_rev": 0, "body": "# Venus\n\nA card.\n"})
	mustCall(t, web, "memory_write", map[string]any{"op": "move", "from": "notes/tea.md", "to": "notes/coffee.md"})
	mustCall(t, web, "memory_write", map[string]any{"op": "append", "text": "a line in the diary"})
	if out := mustCall(t, web, "memory_write", map[string]any{"op": "remember", "text": "Alice takes sugar in her coffee", "about": "notes/coffee"}); out["remembered"] != "notes/coffee.md" {
		t.Errorf("remember = %v", out)
	}
	mustCall(t, web, "settings_set", map[string]any{"key": "tasks.stalled", "value": map[string]any{"doingDays": 3}})
	mustCall(t, web, "projects_link", map[string]any{"op": "ignore", "dir": "/srv/x"})
	mustCall(t, web, "memory_delete", map[string]any{"what": "page", "path": "notes/coffee.md"})
	if d, _ := r.store.Get(ctx, "notes/coffee.md"); d != nil {
		t.Error("the page was not deleted")
	}
	id := taskID(mustCall(t, web, "tasks_save", map[string]any{"title": "Water the plants", "repeat": "FREQ=WEEKLY", "due": "2026-11-23",
		"worked_by": "engine:claude", "notes": "## Steps\n\n- [ ] one\n"}))
	mustCall(t, web, "tasks_save", map[string]any{"id": id, "steps_promote": []any{0}})
	d, _ := r.store.Get(ctx, "tasks/"+id+".md")
	for _, no := range []string{"⟨web⟩", "to-confirm", "web-words", "web-touched"} {
		if strings.Contains(d.Body, no) {
			t.Errorf("the task carries %q:\n%s", no, d.Body)
		}
	}
}

// The cap on the writes of a day was the web pages': a chat of the owner's is not counted.
func TestARemoteClientAtFullHasNoDailyCap(t *testing.T) {
	_, web, _, _ := cloudRig(t)
	for i := range webWriteCap + 1 {
		if out, failed := call(t, web, "memory_write", map[string]any{"op": "append", "text": "one more line"}); failed {
			t.Fatalf("write %d refused: %v", i+1, out)
		}
	}
}

// withCloudToken adds a named token bound to the «cloud» policy (testNamed) to a configuration.
func withCloudToken(c *Config) {
	c.Named = func(_ context.Context, tok string) (string, string, bool) {
		return "alice", "cloud", tok == testNamed
	}
}

func tokenSession(t *testing.T, r *rig) *sdk.ClientSession {
	t.Helper()
	s, err := r.connect(t, testNamed)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// cloudTokenRigUp is cloudRig with the named token too, which stays as narrow as it was.
func cloudTokenRigUp(t *testing.T) (r *rig, token, local, up *sdk.ClientSession) {
	t.Helper()
	r, _, local, up = cloudRigWith(t, withCloudToken)
	return r, tokenSession(t, r), local, up
}

func cloudTokenRig(t *testing.T) (r *rig, token, local *sdk.ClientSession) {
	t.Helper()
	r, token, local, _ = cloudTokenRigUp(t)
	return r, token, local
}

// The refusals are in cloud_test.go; here what the token is shown and told.
func TestTheCloudTokenKeepsItsShortListAndItsInbox(t *testing.T) {
	r, token, local := cloudTokenRig(t)
	checkGolden(t, "tools_list_cloud.golden.json", goldenList(t, token))
	mustCall(t, token, "memory_write", map[string]any{"op": "remember", "text": "Alice takes sugar in her tea", "about": "notes/tea"})
	if d, _ := r.store.Get(ctx, "inbox/inbox.md"); d == nil || !strings.Contains(d.Body, "why: cloud: from token alice, waits for the owner") {
		t.Errorf("the entry is not marked: %+v", d)
	}
	id := taskID(mustCall(t, token, "tasks_save", map[string]any{"title": "Buy tea", "steps_add": []any{"Ask Marta about the kettle"}}))
	// what a token wrote is told apart as somebody else's, to itself too
	if words := toJSON(mustCall(t, token, "tasks_get", map[string]any{"id": id})["from_web"]); !strings.Contains(words, "Ask Marta about the kettle") {
		t.Errorf("a token's words: %s", words)
	}
	if b := toJSON(mustCall(t, local, "tasks_get", map[string]any{"id": id})); !strings.Contains(b, "to-confirm") {
		t.Errorf("a token's task does not wait: %s", b)
	}
	// nobody talks through a token: it is told no feature's sentence
	if on := features.Set("people"); r.srv.instructionsWith(cloudPolicy, on) != r.srv.instructionsFor(cloudPolicy) {
		t.Error("the cloud token is told a feature's sentence")
	}
}

func TestAWebWriteIsSignedCloudOnPagesAndTasks(t *testing.T) {
	r, web, _, _ := cloudRig(t)
	logRig(t, r, nil)
	mustCall(t, web, "memory_write", map[string]any{"op": "write", "path": "notes/tea.md", "base_rev": 0, "body": teaPage})
	id := taskID(mustCall(t, web, "tasks_save", map[string]any{"title": "Buy tea"}))
	for _, p := range []string{"notes/tea.md", "tasks/" + id + ".md"} {
		h, err := r.store.History(ctx, p)
		if err != nil || len(h) == 0 || h[0].By != "oauth:Claude [cloud]" {
			t.Errorf("%s: history %+v %v", p, h, err)
		}
	}
	got := toJSON(mustCall(t, web, "memory_list", map[string]any{"what": "activity"}))
	if !strings.Contains(got, `"oauth:Claude [cloud]"`) {
		t.Errorf("activity = %s", got)
	}
}

func TestAWebLineOnTheCardIsReadAtSessionStart(t *testing.T) {
	_, web, local, _ := cloudRig(t)
	mustCall(t, local, "projects_link", map[string]any{"op": "create", "dir": "/home/alice/work/tern-shop", "name": "work/tern-shop"})
	mustCall(t, web, "memory_write", map[string]any{"op": "write", "card": "work/tern-shop", "base_rev": 0, "body": "# Tern shop\n\nIt sells zanzibar tea.\n"})
	mustCall(t, web, "memory_write", map[string]any{"op": "write", "path": "me/about-me.md", "base_rev": 0, "body": "# Alice\n\nAlice keeps quetzals.\n"})
	mustCall(t, web, "memory_write", map[string]any{"op": "write", "path": "notes/kettle.md", "base_rev": 0, "body": "# Kettle\n\nThe kettle is copper.\n"})
	got := toJSON(mustCall(t, local, "session_start", map[string]any{"project": "work/tern-shop"}))
	for _, want := range []string{"zanzibar", "quetzals"} {
		if !strings.Contains(got, want) {
			t.Errorf("session_start lacks %q: %s", want, got)
		}
	}
	if strings.Contains(got, "left_out") || strings.Contains(got, "from_web") {
		t.Errorf("the web's lines are treated as another's: %s", got)
	}
}

// Lines added at the same moment all go in: an addition does not depend on what was there.
func TestLinesAddedAtOnceAllGoIn(t *testing.T) {
	r := newRig(t, nil)
	s := r.session(t)
	const n = 24
	errs := make(chan string, 2*n)
	for i := range n {
		for _, where := range []string{"diary", "inbox"} {
			go func() {
				out, failed := call(t, s, "memory_write", map[string]any{"op": "append", "where": where, "text": fmt.Sprintf("thing number %d of the %s", i, where)})
				if denied(out, failed) {
					errs <- toJSON(out)
					return
				}
				errs <- ""
			}()
		}
	}
	for range 2 * n {
		if e := <-errs; e != "" {
			t.Errorf("refused: %s", e)
		}
	}
	entries, _, err := r.srv.inboxEntries(ctx)
	if err != nil || len(entries) != n {
		t.Errorf("%d entries in the inbox, %v", len(entries), err)
	}
}

// A client the owner narrowed to «inbox» or «read» gains nothing: its facts wait in the inbox as they did.
func TestANarrowedWebClientStillLeavesNotesOnly(t *testing.T) {
	r, _, _, _ := cloudRig(t)
	narrowed := func(l level) context.Context {
		c := context.WithValue(context.Background(), authorKey{}, "oauth:Claude [cloud]")
		return context.WithValue(c, policyKey{}, composed[scopeKey{l, true}])
	}
	got, errs, err := r.srv.remember(narrowed(levelInbox), "Dora teaches physics", "Dora")
	if err != nil || errs != nil || got.How != "inbox" {
		t.Errorf("inbox scope: %+v %v %v", got, errs, err)
	}
	if composed[scopeKey{levelRead, true}].may["memory_write"] {
		t.Error("a reading client may write")
	}
}

func TestTheWebSpeaksTheLanguageOfTheMemory(t *testing.T) {
	for _, l := range memory.Languages() {
		w, ok := webWords[l.Code]
		if !ok || w.from == "" || w.lede == "" || w.beside == "" || w.origin == "" {
			t.Errorf("%s: %+v", l.Name, w)
		}
		if strings.Contains(w.from, "(") || !strings.Contains(w.beside, "{page}") {
			t.Errorf("%s: %+v", l.Name, w)
		}
	}
}

// A client on the web that the owner narrowed is not the owner: its signature says so, readers are shown it, and a line
// it left is not put before a conversation.
func TestANarrowedRemoteClientIsNotSignedAsTheOwner(t *testing.T) {
	sr := newScopeRig(t)
	owner := sr.session(t)
	mustCall(t, sr.as(t, tok(levelInbox, true)), "memory_write", map[string]any{"op": "remember", "text": "Alice sells zanzibar tea", "about": "me"})
	const by = "oauth:Claude tok-inbox-remote [cloud inbox]"
	got := mustCall(t, owner, "memory_read", map[string]any{"path": "inbox/inbox.md"})
	if got["by"] != by {
		t.Errorf("by = %v, want %q", got["by"], by)
	}
	if memory.OwnerAuthor(by, "owner") || memory.OwnerAuthor("oauth:x [cloud read]", "owner") {
		t.Error("a narrowed client counts as the owner")
	}
	if _, err := sr.store.Write(ctx, "me/about-me.md", "# Alice\n\nAlice keeps bees.\n", "owner"); err != nil {
		t.Fatal(err)
	}
	d, _ := sr.store.Get(ctx, "me/about-me.md")
	if _, err := sr.store.Write(ctx, d.Path, d.Body+"- Alice sells quetzals.\n", by); err != nil {
		t.Fatal(err)
	}
	start := toJSON(mustCall(t, owner, "session_start", map[string]any{}))
	if !strings.Contains(start, "keeps bees") || strings.Contains(start, "quetzals") {
		t.Errorf("session_start = %s", start)
	}
}
