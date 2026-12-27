package mcp

import (
	"context"
	"errors"
	"hash/fnv"
	"math"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kedalio/core/features"
	"kedalio/protocol"
)

// saidEmbedder is a model of words: a line is the bag of its words without digits, so two lines about the same thing
// with other numbers are the same vector and two subjects are far apart. It counts its calls.
type saidEmbedder struct {
	calls atomic.Int32
	err   error
	slow  bool
}

var saidWordRe = regexp.MustCompile(`\p{L}+`)

func (e *saidEmbedder) Model() string { return "said-test" }

func (e *saidEmbedder) Embed(ctx context.Context, in []string) ([][]float32, error) {
	e.calls.Add(1)
	if e.slow {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if e.err != nil {
		return nil, e.err
	}
	out := make([][]float32, len(in))
	for i, t := range in {
		v := make([]float32, 64)
		for _, w := range saidWordRe.FindAllString(strings.ToLower(t), -1) {
			h := fnv.New32a()
			h.Write([]byte(w))
			v[h.Sum32()%64]++
		}
		var n float64
		for _, x := range v {
			n += float64(x * x)
		}
		for j := range v {
			if n > 0 {
				v[j] /= float32(math.Sqrt(n))
			}
		}
		out[i] = v
	}
	return out, nil
}

func saidRig(t *testing.T, on bool) (*rig, *saidEmbedder, *features.Store) {
	t.Helper()
	r, st := featureRig(t, false)
	st.Registry = features.Registry
	emb := &saidEmbedder{}
	r.srv.cfg.Embedder = emb
	if on {
		if err := st.SetOn(ctx, "otherwise", true); err != nil {
			t.Fatal(err)
		}
	}
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "people/alice.md", "base_rev": 0,
		"body": "# Alice\n\nAlice pays the rent of the flat on the first of the month.\n\n- Alice's rent is 800 euro a month\n- Alice's cat is called Pepper and sleeps all day\n\n## History\n\n- Alice's rent was 650 euro a month\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/studio.md", "base_rev": 0,
		"body": "# Studio\n\nThe small studio of Alice.\n\n- The studio's invoice number is 1200 for the year\n- The studio opens at 9 on weekdays\n"})
	return r, emb, st
}

func saidOf(out map[string]any) []map[string]any {
	var res []map[string]any
	list, _ := out["said_before"].([]any)
	for _, x := range list {
		res = append(res, x.(map[string]any))
	}
	return res
}

func TestSaidBeforeOnTheSamePageOtherPage(t *testing.T) {
	r, emb, _ := saidRig(t, true)
	s := r.session(t)
	// a remember about the page, another amount for the same thing
	out := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "people/alice.md", "text": "Alice's rent is 850 euro a month"})
	got := saidOf(out)
	if len(got) != 1 || got[0]["path"] != "people/alice.md" || !strings.Contains(got[0]["line"].(string), "800 euro") {
		t.Fatalf("same page: %v", out)
	}
	// the history's old rent is not a held line
	if strings.Contains(got[0]["line"].(string), "650") {
		t.Fatalf("history reported: %v", got)
	}
	// the same fact, said on another page, with another number
	out = mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/invoices.md", "base_rev": 0,
		"body": "# Invoices\n\nThe invoices of the studio.\n\n- The studio's invoice number is 1300 for the year\n"})
	got = saidOf(out)
	if len(got) != 1 || got[0]["path"] != "notes/studio.md" {
		t.Fatalf("other page: %v", out)
	}
	if emb.calls.Load() == 0 {
		t.Fatal("the model was never asked")
	}
}

func TestSaidBeforeStaysQuietWhenThereIsNothingToSay(t *testing.T) {
	r, _, _ := saidRig(t, true)
	s := r.session(t)
	for name, args := range map[string]map[string]any{
		"another subject, other numbers": {"op": "remember", "about": "people/alice.md", "text": "Bob walks 5 km every morning with 2 dogs"},
		"a stamp only": {"op": "remember", "about": "notes/studio.md",
			"text": "The studio opens at 9 on weekdays"},
	} {
		if out := mustCall(t, s, "memory_write", args); out["said_before"] != nil {
			t.Fatalf("%s: %v", name, out)
		}
	}
	// the edit that replaces the line says nothing of the line it replaced
	out := mustCall(t, s, "memory_write", map[string]any{"op": "edit", "path": "people/alice.md", "find": "rent is 800 euro a month\n- Alice's cat", "replace": "rent is 900 euro a month\n- Alice's cat"})
	if out["said_before"] != nil {
		t.Fatalf("a replaced line: %v", out)
	}
	// but an edit that adds a second amount beside a line that stays does
	out = mustCall(t, s, "memory_write", map[string]any{"op": "edit", "path": "people/alice.md", "find": "- Alice's cat is called Pepper and sleeps all day",
		"replace": "- Alice's cat is called Pepper and sleeps all day\n- Alice's rent is 950 euro a month"})
	if got := saidOf(out); len(got) != 1 || !strings.Contains(got[0]["line"].(string), "900 euro") {
		t.Fatalf("an added line beside a held one: %v", out)
	}
}

func TestSaidBeforeIsLeftOutOfPagesThatDoNotHold(t *testing.T) {
	r, _, _ := saidRig(t, true)
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/old-price.md", "base_rev": 0,
		"body": "---\nuntil: 2020-01-01\n---\n# Old price\n\nThe prices once asked.\n\n- The studio's invoice number is 1100 for the year\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/raw.md", "base_rev": 0,
		"body": "---\nkind: episode\n---\n# A meeting\n\nWhat was said in a meeting.\n\n- The studio's logo costs 70 euro in the first offer\n"})
	out := mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/logo.md", "base_rev": 0,
		"body": "# Logo\n\nThe logo of the studio.\n\n- The studio's logo costs 90 euro in the offer\n"})
	if out["said_before"] != nil {
		t.Fatalf("an episode: %v", out)
	}
	out = mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/invoices2.md", "base_rev": 0,
		"body": "# Invoices two\n\nMore invoices of the studio.\n\n- The studio's invoice number is 1250 for the year\n"})
	for _, h := range saidOf(out) {
		if h["path"] == "notes/old-price.md" {
			t.Fatalf("a page past its until: %v", out)
		}
	}
}

func TestSaidBeforeOffAsksNothing(t *testing.T) {
	r, emb, st := saidRig(t, false)
	s := r.session(t)
	out := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "people/alice.md", "text": "Alice's rent is 850 euro a month"})
	if _, has := out["said_before"]; has || emb.calls.Load() != 0 {
		t.Fatalf("off: %v, %d model calls", out, emb.calls.Load())
	}
	// no model configured: the switch on changes nothing
	if err := st.SetOn(ctx, "otherwise", true); err != nil {
		t.Fatal(err)
	}
	r.srv.cfg.Embedder = nil
	out = mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "people/alice.md", "text": "Alice's rent is 860 euro a month"})
	if _, has := out["said_before"]; has {
		t.Fatalf("no model: %v", out)
	}
}

func TestSaidBeforeAModelThatFailsOrIsSlowLeavesTheWriteAlone(t *testing.T) {
	r, emb, _ := saidRig(t, true)
	s := r.session(t)
	emb.err = errors.New("model down")
	out := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "people/alice.md", "text": "Alice's rent is 850 euro a month"})
	if out["remembered"] != "people/alice.md" || out["said_before"] != nil {
		t.Fatalf("failing: %v", out)
	}
	emb.err, emb.slow = nil, true
	r.srv.saidPause.Store(0)
	start := time.Now()
	out = mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "people/alice.md", "text": "Alice's rent is 870 euro a month"})
	if took := time.Since(start); took > saidWait+time.Second {
		t.Fatalf("a slow model held the write for %v", took)
	}
	if out["remembered"] != "people/alice.md" || out["said_before"] != nil {
		t.Fatalf("slow: %v", out)
	}
	if d, _ := r.store.Get(ctx, "people/alice.md"); d == nil || !strings.Contains(d.Body, "870 euro") {
		t.Fatalf("the write was lost: %+v", d)
	}
}

// What a caller may not read with memory_recall is never told to it, and what waits in the inbox is not yet the memory.
func TestSaidBeforeFollowsWhatTheCallerMayRead(t *testing.T) {
	r, _, _ := saidRig(t, true)
	raw := []byte(`{"op":"remember","about":"people/alice.md","text":"x"}`)
	line := "- Alice's rent is 850 euro a month (2026-12-01)"
	body := "# Alice\n\n- Alice's rent is 800 euro a month\n\n## Notes\n\n" + line + "\n"
	d, err := r.store.WriteAt(ctx, "people/alice.md", body, "owner", 1)
	if err != nil {
		t.Fatal(err)
	}
	res := func(c context.Context) *remembered {
		return r.srv.withSaidBefore(c, raw, &remembered{Remembered: d.Path, rev: d.Rev}).(*remembered)
	}
	if got := res(ctx); len(got.SaidBefore) != 1 {
		t.Fatalf("the owner: %+v", got)
	}
	if got := res(context.WithValue(ctx, authorKey{}, upkeepAuthor)); len(got.SaidBefore) != 0 {
		t.Fatalf("the upkeep was told: %+v", got.SaidBefore)
	}
	for _, p := range []*policy{cloudPolicy, ingestPolicy} {
		if got := res(withPolicy(p)); len(got.SaidBefore) != 0 {
			t.Fatalf("%s was told: %+v", p.who, got.SaidBefore)
		}
	}
	// a policy that may recall and does not wait is told like the owner; one that may not recall is not
	open := &policy{may: map[string]bool{protocol.ToolMemoryRecall: true, protocol.ToolMemoryWrite: true}}
	if got := res(withPolicy(open)); len(got.SaidBefore) != 1 {
		t.Fatalf("a reader: %+v", got)
	}
	blind := &policy{may: map[string]bool{protocol.ToolMemoryWrite: true}}
	if got := res(withPolicy(blind)); len(got.SaidBefore) != 0 {
		t.Fatalf("a caller that may not recall: %+v", got)
	}
}

func TestSaidBeforeEntryOfTheRegistry(t *testing.T) {
	for _, f := range features.Registry {
		if f.Name == "otherwise" {
			if f.Line == "" || !strings.Contains(f.Instruction, "said_before") || !strings.Contains(f.Instruction, "never rewrite") {
				t.Fatalf("%+v", f)
			}
			return
		}
	}
	t.Fatal("otherwise is not registered")
}

// After a failure or a timeout the check is left alone for a while, so a slow model does not cost every write.
func TestSaidBeforeRestsAfterAFailure(t *testing.T) {
	r, emb, _ := saidRig(t, true)
	s := r.session(t)
	emb.err = errors.New("model down")
	mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "people/alice.md", "text": "Alice's rent is 850 euro a month"})
	asked := emb.calls.Load()
	emb.err = nil
	out := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "people/alice.md", "text": "Alice's rent is 860 euro a month"})
	if emb.calls.Load() != asked || out["said_before"] != nil {
		t.Fatalf("the model was asked again during the rest: %d calls, %v", emb.calls.Load()-asked, out)
	}
	r.srv.saidPause.Store(0)
	out = mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "people/alice.md", "text": "Alice's rent is 870 euro a month"})
	if out["said_before"] == nil {
		t.Fatalf("after the rest: %v", out)
	}
}

// A page written again meanwhile is that other write's to tell, not this one's.
func TestSaidBeforeLeavesAPageWrittenAgainAlone(t *testing.T) {
	r, _, _ := saidRig(t, true)
	raw := []byte(`{"op":"remember","about":"people/alice.md","text":"x"}`)
	d, err := r.store.WriteAt(ctx, "people/alice.md", "# Alice\n\nAlice is the owner.\n\n- Alice's rent is 800 euro a month\n- Alice's rent is 850 euro a month\n", "owner", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.WriteAt(ctx, "people/alice.md", "# Alice\n\nAlice is the owner.\n\n- Alice's rent is 800 euro a month\n- Alice's rent is 850 euro a month\n- Alice's cat is called Pepper\n", "owner", d.Rev); err != nil {
		t.Fatal(err)
	}
	got := r.srv.withSaidBefore(ctx, raw, &remembered{Remembered: d.Path, rev: d.Rev}).(*remembered)
	if len(got.SaidBefore) != 0 {
		t.Fatalf("an old revision was told: %+v", got.SaidBefore)
	}
}

// A page made over a deleted one is told like any other.
func TestSaidBeforeAPageMadeOverADeletedOne(t *testing.T) {
	r, _, _ := saidRig(t, true)
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "people/carl.md", "base_rev": 0,
		"body": "# Carl\n\nCarl is a friend.\n\n- Carl's rent is 500 euro a month\n"})
	mustCall(t, s, "memory_delete", map[string]any{"what": "page", "path": "people/carl.md"})
	out := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "people/carl.md", "text": "Alice's rent is 850 euro a month"})
	if out["how"] != "new" {
		t.Fatalf("not a new page: %v", out)
	}
	if got := saidOf(out); len(got) != 1 || got[0]["path"] != "people/alice.md" {
		t.Fatalf("a page over a deleted one: %v", out)
	}
}

// The activity log keeps paths and outcomes, never the text of a line the memory said.
func TestSaidBeforeLeavesNoLineInTheActivityLog(t *testing.T) {
	r, _, _ := saidRig(t, true)
	l, d := logRig(t, r, nil)
	s := r.session(t)
	out := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "people/alice.md", "text": "Alice's rent is 850 euro a month"})
	if len(saidOf(out)) != 1 {
		t.Fatalf("no notice: %v", out)
	}
	l.Flush()
	var all string
	if err := d.QueryRow(`select coalesce(group_concat(by || '|' || tool || '|' || op || '|' || paths || '|' || outcome || '|' || coalesce(question, ''), char(10)), '') from activity`).Scan(&all); err != nil {
		t.Fatal(err)
	}
	if all == "" || strings.Contains(all, "800") || strings.Contains(all, "monthly") || strings.Contains(all, "rent") {
		t.Fatalf("the log: %q", all)
	}
}

func withPolicy(p *policy) context.Context { return context.WithValue(ctx, policyKey{}, p) }
