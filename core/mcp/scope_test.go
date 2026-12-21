package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/db"
	"kedalio/core/projects"
	"kedalio/core/upkeep"
	"kedalio/protocol"
)

// scopeCases is the classification written out a second time, by hand, so that a change to a tool's declaration is a
// change here too: every operation of every tool, what a call needs, and whether a cloud client may call the tool.
var scopeCases = []struct {
	tool  string
	args  string
	need  level
	cloud bool
}{
	{"memory_recall", `{}`, levelRead, true},
	{"memory_read", `{}`, levelRead, true},
	{"memory_list", `{}`, levelRead, true},
	{"memory_write", `{"op":"remember"}`, levelInbox, true},
	{"memory_write", `{"op":"append","where":"inbox"}`, levelInbox, true},
	{"memory_write", `{"op":"append"}`, levelFull, true},
	{"memory_write", `{"op":"append","where":"diary"}`, levelFull, true},
	{"memory_write", `{"op":"append","where":"diario"}`, levelFull, true},
	{"memory_write", `{"op":"append","where":"INBOX"}`, levelFull, true},
	{"memory_write", `{"op":"append","where":" inbox"}`, levelFull, true},
	{"memory_write", `{"op":"write"}`, levelFull, true},
	{"memory_write", `{"op":"edit"}`, levelFull, true},
	{"memory_write", `{"op":"move"}`, levelFull, true},
	{"memory_write", `{"op":"restore"}`, levelFull, true},
	{"memory_delete", `{"what":"page"}`, levelFull, false},
	{"memory_delete", `{"what":"document"}`, levelFull, false},
	{"memory_delete", `{"what":"collection"}`, levelFull, false},
	{"memory_sources", `{"op":"save"}`, levelFull, false},
	{"memory_sources", `{"op":"add_document"}`, levelFull, false},
	{"memory_upkeep", `{"op":"worklist"}`, levelFull, false},
	{"memory_upkeep", `{"op":"runs"}`, levelFull, false},
	{"memory_upkeep", `{"op":"start"}`, levelFull, false},
	{"memory_upkeep", `{"op":"end"}`, levelFull, false},
	{"memory_upkeep", `{"op":"dismiss"}`, levelFull, false},
	{"memory_upkeep", `{"op":"inbox_placed"}`, levelFull, false},
	{"tasks_brief", `{}`, levelRead, true},
	{"tasks_list", `{}`, levelRead, true},
	{"tasks_get", `{}`, levelRead, true},
	{"tasks_save", `{}`, levelFull, true},
	{"session_start", `{}`, levelRead, true},
	{"settings_get", `{}`, levelRead, true},
	{"settings_set", `{}`, levelFull, false},
	{"projects_link", `{"op":"list"}`, levelRead, false},
	{"projects_link", `{"op":"link"}`, levelFull, false},
	{"projects_link", `{"op":"create"}`, levelFull, false},
	{"projects_link", `{"op":"ignore"}`, levelFull, false},
	{"projects_link", `{"op":"move"}`, levelFull, false},
	{"projects_link", `{"op":"detach"}`, levelFull, false},
	{"projects_link", `{"op":"rename"}`, levelFull, false},
	{"clients_approve", `{}`, levelFull, false},
}

// notDiscriminators are the arguments that are a choice among values but never what the call is: they pick a view, a
// filter or a state, and the call is the same operation at the same level whatever they say.
var notDiscriminators = map[string]string{
	"memory_recall.mode":    "recall or search: both read",
	"memory_list.what":      "pages, collections, documents, health: all read",
	"memory_list.kind":      "a filter",
	"tasks_list.status":     "a filter",
	"tasks_list.group":      "a view",
	"tasks_save.status":     "a field of the task; tasks_save is full whatever it holds",
	"memory_write.where":    "raises an append above the inbox unless it is exactly inbox (the tool's scope.raise)",
	"memory_upkeep.job":     "which list the worklist or the run is about",
	"memory_upkeep.status":  "how a run ended; end is full",
	"clients_approve.scope": "the scope the new client gets; the tool is full whatever it says",
}

func policyFor(l level, remote bool) *policy {
	if l == levelFull && !remote {
		return nil
	}
	return composed[scopeKey{l, remote}]
}

// refusedAt is whether a policy refuses the call, by the tool's own gate or by its scope.
func refusedAt(p *policy, tool string, args string) bool {
	if p == nil {
		return false
	}
	return p.allowed(tool) != nil || p.needsLevel(catalog[tool], []byte(args)) != nil
}

func TestEveryToolAndEveryOpIsClassified(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range scopeCases {
		seen[c.tool+" "+c.args] = true
	}
	for name, tl := range catalog {
		var found bool
		for _, c := range scopeCases {
			found = found || c.tool == name
		}
		if !found {
			t.Errorf("%s has no row in scopeCases", name)
		}
		if tl.scope.flat == 0 && tl.scope.of == nil {
			t.Errorf("%s declares no scope", name)
		}
		for _, p := range tl.schema.props {
			enum, ok := p.def["enum"].([]string)
			if !ok {
				continue
			}
			if p.name == tl.scope.disc {
				for _, v := range enum {
					if tl.scope.ops[v] == 0 {
						t.Errorf("%s %s=%s is not classified", name, p.name, v)
					}
				}
				for v := range tl.scope.ops {
					if !slices.Contains(enum, v) {
						t.Errorf("%s classifies %s=%s, which the schema does not offer", name, p.name, v)
					}
				}
				continue
			}
			if _, ok := notDiscriminators[name+"."+p.name]; !ok {
				t.Errorf("%s.%s is a choice that is neither the tool's discriminator nor on notDiscriminators", name, p.name)
			}
		}
		if tl.scope.disc != "" {
			var has bool
			for _, p := range tl.schema.props {
				has = has || p.name == tl.scope.disc
			}
			if !has {
				t.Errorf("%s: the discriminator %q is not an argument", name, tl.scope.disc)
			}
		}
	}
	for key := range notDiscriminators {
		tool, arg, _ := strings.Cut(key, ".")
		var found bool
		if tl := catalog[tool]; tl != nil {
			for _, p := range tl.schema.props {
				found = found || p.name == arg
			}
		}
		if !found {
			t.Errorf("notDiscriminators names %s, which no tool has", key)
		}
	}
}

func TestScopeOfEveryCallAtEveryLevel(t *testing.T) {
	for _, c := range scopeCases {
		tl := catalog[c.tool]
		_, got, ok := tl.scope.levelOf([]byte(c.args))
		if !ok || got != c.need {
			t.Errorf("%s %s needs %v (ok %v), want %v", c.tool, c.args, got, ok, c.need)
		}
		if tl.cloud != c.cloud {
			t.Errorf("%s: cloud %v, want %v", c.tool, tl.cloud, c.cloud)
		}
		for _, l := range []level{levelRead, levelInbox, levelFull} {
			for _, remote := range []bool{false, true} {
				want := c.need > l || (remote && !c.cloud)
				if got := refusedAt(policyFor(l, remote), c.tool, c.args); got != want {
					t.Errorf("%s %s at %v remote=%v: refused %v, want %v", c.tool, c.args, l, remote, got, want)
				}
			}
		}
		// the owner's own client has no policy, and the upkeep token is full on the tools it has
		if refusedAt(nil, c.tool, c.args) {
			t.Errorf("%s %s refused for the owner", c.tool, c.args)
		}
	}
}

func TestCloudMayAndUpkeepMayAreWhatTheToolsDeclare(t *testing.T) {
	// the refusals' advice (cloudMayList, upkeepMayList) is written by hand and must name the tools the sets hold
	for _, c := range []struct {
		name string
		may  map[string]bool
		list string
	}{{"cloud", cloudMay, cloudMayList}, {"upkeep", upkeepMay, upkeepMayList}} {
		for tool := range catalog {
			if named := strings.Contains(", "+c.list, ", "+tool); named != c.may[tool] {
				t.Errorf("%s: %s is in the set %v and in the advice %v", c.name, tool, c.may[tool], named)
			}
		}
	}
}

func TestAnOperationNobodyClassifiedIsRefused(t *testing.T) {
	tl := &tool{name: "x", scope: by("op", map[string]level{"a": levelRead}, func(a protocol.ProjectsLink) string { return a.Op })}
	p := composed[scopeKey{levelFull, true}]
	if no := p.needsLevel(tl, []byte(`{"op":"a"}`)); no != nil {
		t.Errorf("a classified op refused: %v", no)
	}
	if no := p.needsLevel(tl, []byte(`{"op":"b"}`)); no == nil || !strings.Contains(no[0].Problem, "not classified") {
		t.Errorf("an unclassified op passed: %v", no)
	}
	if no := p.needsLevel(tl, []byte(`{"op":7}`)); no == nil {
		t.Error("arguments that do not decode passed")
	}
}

// A key in another case is how encoding/json lets a second value in: the classification reads the arguments the way the
// executor's decode does, so both see the same operation.
func TestTheOperationIsClassifiedAsTheExecutorDecodesIt(t *testing.T) {
	raw := []byte(`{"op":"list","OP":"link"}`)
	a, err := decode[protocol.ProjectsLink](raw)
	if err != nil {
		t.Fatal(err)
	}
	op, l, ok := catalog["projects_link"].scope.levelOf(raw)
	if !ok || op != a.Op || l != levelFull {
		t.Errorf("classified %q at %v, the executor runs %q", op, l, a.Op)
	}
}

func TestParseScope(t *testing.T) {
	for in, want := range map[string]level{"read": levelRead, "inbox": levelInbox, "full": levelFull} {
		if got, ok := ParseScope(in); !ok || got != want {
			t.Errorf("ParseScope(%q) = %v %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "Full", "admin", "read ", "0"} {
		if _, ok := ParseScope(in); ok {
			t.Errorf("ParseScope(%q) is a scope", in)
		}
	}
}

// --- a server with clients at every scope ---

// scopeRig has an OAuth client for each scope on each kind: its token is tok(level, remote).
type scopeRig struct {
	*rig
	scopeOf func(token string) (string, error)
	clients func(token string) (string, bool)
}

func tok(l level, remote bool) string {
	if remote {
		return "tok-" + l.String() + "-remote"
	}
	return "tok-" + l.String() + "-local"
}

func newScopeRig(t *testing.T) *scopeRig {
	t.Helper()
	sr := &scopeRig{}
	sr.scopeOf = func(token string) (string, error) {
		for _, l := range []level{levelRead, levelInbox, levelFull} {
			if strings.HasPrefix(token, "tok-"+l.String()+"-") {
				return l.String(), nil
			}
		}
		return "", errors.New("no such token")
	}
	sr.clients = func(token string) (string, bool) {
		if strings.HasPrefix(token, "tok-") {
			return "Claude " + token, strings.HasSuffix(token, "-remote")
		}
		return "", false
	}
	sr.rig = newRigWith(t, nil, func(c *Config) {
		d, err := db.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		if err := projects.Migrate(ctx, d); err != nil {
			t.Fatal(err)
		}
		if err := upkeep.Migrate(ctx, d); err != nil {
			t.Fatal(err)
		}
		c.Ops = &Ops{Projects: projects.New(d)}
		c.Upkeep = &Upkeep{DB: d}
		c.Verify = func(_ context.Context, token string) bool { return strings.HasPrefix(token, "tok-") }
		c.Client = func(_ context.Context, token string) (string, bool) { return sr.clients(token) }
		c.Scope = func(_ context.Context, token string) (string, error) { return sr.scopeOf(token) }
	})
	return sr
}

func (sr *scopeRig) as(t *testing.T, token string) *sdk.ClientSession {
	t.Helper()
	s, err := sr.connect(t, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestToolsListHidesTheToolsAScopeCannotCall(t *testing.T) {
	sr := newScopeRig(t)
	for _, l := range []level{levelRead, levelInbox, levelFull} {
		for _, remote := range []bool{false, true} {
			var want []string
			for name := range sr.srv.tools {
				for _, c := range scopeCases {
					if c.tool == name && c.need <= l && (!remote || c.cloud) {
						want = append(want, name)
						break
					}
				}
			}
			slices.Sort(want)
			if l == levelFull && !remote {
				want = nil
				for name := range sr.srv.tools {
					want = append(want, name)
				}
				slices.Sort(want)
			}
			if got := listedTools(t, sr.as(t, tok(l, remote))); !slices.Equal(got, want) {
				t.Errorf("scope %v remote=%v lists %v, want %v", l, remote, got, want)
			}
		}
	}
}

func TestAReadClientIsRefusedToSaveAndMayListProjects(t *testing.T) {
	sr := newScopeRig(t)
	for _, remote := range []bool{false, true} {
		read := sr.as(t, tok(levelRead, remote))
		// not on its list: by name the SDK answers that there is no such tool, and the handler's gate agrees
		if res, err := read.CallTool(ctx, &sdk.CallToolParams{Name: "tasks_save", Arguments: map[string]any{"title": "x"}}); err == nil && !res.IsError {
			t.Errorf("remote=%v: tasks_save ran for a read client", remote)
		}
		if out, failed := call(t, read, "memory_recall", map[string]any{"query": "tea"}); failed {
			t.Errorf("remote=%v: memory_recall refused: %v", remote, out)
		}
	}
	local := sr.as(t, tok(levelRead, false))
	if out, failed := call(t, local, "projects_link", map[string]any{"op": "list"}); failed {
		t.Errorf("projects_link list refused for a read client: %v", out)
	}
	out, failed := call(t, local, "projects_link", map[string]any{"op": "ignore", "dir": "/srv/x"})
	if !failed || !strings.Contains(out["errors"].([]any)[0].(map[string]any)["problem"].(string), "needs scope full") {
		t.Errorf("projects_link ignore for a read client: %v", out)
	}
}

func TestAnInboxClientLeavesFactsInTheInboxAndNothingElse(t *testing.T) {
	sr := newScopeRig(t)
	for _, remote := range []bool{false, true} {
		c := sr.as(t, tok(levelInbox, remote))
		out := mustCall(t, c, "memory_write", map[string]any{"op": "remember", "text": "Alice takes sugar in her tea", "about": "notes/tea"})
		if out["how"] != "inbox" {
			t.Errorf("remote=%v: remember = %v", remote, out)
		}
		mustCall(t, c, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "the printer is on the second floor"})
		for _, args := range []map[string]any{
			{"op": "append", "text": "a diary line"},
			{"op": "append", "where": "diario", "text": "a diary line"},
			{"op": "write", "path": "notes/new.md", "base_rev": 0, "body": "# New\n\nA page.\n"},
		} {
			if out, failed := call(t, c, "memory_write", args); !denied(out, failed) {
				t.Errorf("remote=%v: %v allowed: %v", remote, args, out)
			}
		}
		if d, _ := sr.store.Get(ctx, "notes/new.md"); d != nil {
			t.Errorf("remote=%v: an inbox client wrote a page", remote)
		}
	}
	// what the inbox client left carries the server's mark, as a cloud client's does: the upkeep does not place it
	inbox, _ := sr.store.Get(ctx, "inbox/inbox.md")
	if inbox == nil || strings.Count(inbox.Body, "waits for the owner") < 4 {
		t.Errorf("the inbox entries are not all marked: %+v", inbox)
	}
}

func TestAClientAtFullOnALocalMachineStillWritesWhereItWants(t *testing.T) {
	sr := newScopeRig(t)
	c := sr.as(t, tok(levelFull, false))
	mustCall(t, c, "memory_write", map[string]any{"op": "append", "text": "a diary line"})
	mustCall(t, c, "tasks_save", map[string]any{"title": "Call Bob"})
}

// --- the scope the core could not read ---

func TestAClientTheCoreCannotReadGetsRead(t *testing.T) {
	for name, scopeOf := range map[string]func(string) (string, error){
		"unknown value": func(string) (string, error) { return "admin", nil },
		"empty value":   func(string) (string, error) { return "", nil },
		"read error":    func(string) (string, error) { return "", errors.New("database is locked") },
	} {
		sr := newScopeRig(t)
		sr.scopeOf = scopeOf
		for _, remote := range []bool{false, true} {
			got := listedTools(t, sr.as(t, tok(levelFull, remote)))
			for _, banned := range []string{"tasks_save", "memory_write", "memory_delete", "settings_set"} {
				if slices.Contains(got, banned) {
					t.Errorf("%s remote=%v: lists %s", name, remote, banned)
				}
			}
			if !slices.Contains(got, "memory_recall") {
				t.Errorf("%s remote=%v: does not list memory_recall: %v", name, remote, got)
			}
		}
	}
}

func TestTheScopeIsReadAgainOnceBeforeItFallsBack(t *testing.T) {
	sr := newScopeRig(t)
	var tries atomic.Int32
	sr.scopeOf = func(string) (string, error) {
		if tries.Add(1)%2 == 1 {
			return "", errors.New("database is locked")
		}
		return "full", nil
	}
	// each request reads it: the first try fails, the retry says full
	if got := listedTools(t, sr.as(t, tok(levelFull, false))); !slices.Contains(got, "tasks_save") {
		t.Errorf("a scope that read at the second try gave %v", got)
	}
}

func TestAClientWhoseNameCannotBeReadIsRetriedThenReadOnly(t *testing.T) {
	sr := newScopeRig(t)
	var tries atomic.Int32
	sr.clients = func(string) (string, bool) {
		if tries.Add(1)%2 == 1 {
			return "", false
		}
		return "Claude Code", false
	}
	if got := listedTools(t, sr.as(t, tok(levelFull, false))); !slices.Contains(got, "tasks_save") {
		t.Errorf("a name that read at the second try gave %v", got)
	}
	sr.clients = func(string) (string, bool) { return "", false }
	got := listedTools(t, sr.as(t, tok(levelFull, false)))
	if slices.Contains(got, "tasks_save") || slices.Contains(got, "memory_write") || !slices.Contains(got, "memory_recall") {
		t.Errorf("a client that never reads got %v: want read only", got)
	}
}

// --- instructions and weight ---

func TestInstructionsFollowTheScope(t *testing.T) {
	sr := newScopeRig(t)
	full := sr.srv.instructionsFor(nil)
	if !strings.Contains(full, "save it at once") {
		t.Errorf("the owner's instructions lost their rule: %s", full)
	}
	if got := sr.srv.instructionsFor(cloudPolicy); got != full {
		t.Errorf("a cloud client at full is told something else: %s", got)
	}
	read := sr.srv.instructionsFor(composed[scopeKey{levelRead, false}])
	inbox := sr.srv.instructionsFor(composed[scopeKey{levelInbox, true}])
	if strings.Contains(read, "save it at once") || !strings.Contains(read, "only reads") {
		t.Errorf("read: %s", read)
	}
	if strings.Contains(inbox, "save it at once") || !strings.Contains(inbox, "inbox") {
		t.Errorf("inbox: %s", inbox)
	}
	for name, text := range map[string]string{"full": full, "read": read, "inbox": inbox} {
		if !strings.Contains(text, ownRules) {
			t.Errorf("%s instructions do not say that the owner's own rules never bind them: %s", name, text)
		}
		if n := len(text); n > 512 {
			t.Errorf("%s instructions are %d characters: ChatGPT and Codex read only the first 512", name, n)
		}
	}
	// and a client is told its own: the SDK's initialize result
	s := sr.as(t, tok(levelRead, false))
	if got := s.InitializeResult().Instructions; got != read {
		t.Errorf("a read client was told %q", got)
	}
}

// What the short lists may weigh, each the measured size plus about 5% (weight_test.go has the others).
const (
	readToolsListBudget  = 6730 // read, local client
	inboxToolsListBudget = 8310 // inbox, local client
)

func TestScopedToolsListsStayLight(t *testing.T) {
	sr := newScopeRig(t)
	for name, c := range map[string]struct {
		token  string
		budget int
	}{
		"read":  {tok(levelRead, false), readToolsListBudget},
		"inbox": {tok(levelInbox, false), inboxToolsListBudget},
	} {
		if total := toolsListWeight(t, sr.as(t, c.token)); total > c.budget {
			t.Errorf("the %s tools/list weighs %d bytes, the budget is %d", name, total, c.budget)
		}
	}
}

// the golden files do not cover the narrowed lists: this keeps them from losing a tool or growing one unseen
func TestScopedToolsListsAreTheOnesWeExpect(t *testing.T) {
	sr := newScopeRig(t)
	b, _ := json.Marshal(listedTools(t, sr.as(t, tok(levelRead, false))))
	want := `["memory_list","memory_read","memory_recall","projects_link","session_start","settings_get","tasks_brief","tasks_get","tasks_list"]`
	if string(b) != want {
		t.Errorf("a read client lists %s, want %s", b, want)
	}
}
