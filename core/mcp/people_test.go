package mcp

import (
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/db"
	"kedalio/core/features"
)

const peopleText = "# Who is speaking\n\nAlice: chemistry, the university; her pages are under people/alice/.\nBob: the garden shop; his pages are under people/bob/.\n"

// peopleRig is an owner's rig with the real feature registry (people off) and the page's language.
func peopleRig(t *testing.T, language string) (*rig, *features.Store) {
	t.Helper()
	var st *features.Store
	r := newLangRig(t, language, func(c *Config) {
		d, err := db.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		if st, err = features.New(ctx, d); err != nil {
			t.Fatal(err)
		}
		st.Registry = features.Registry
		c.Features = st
	})
	return r, st
}

func listJSON(t *testing.T, s *sdk.ClientSession) string {
	t.Helper()
	res, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	return toJSON(res.Tools)
}

func TestPeopleOffChangesNothingEvenWithThePage(t *testing.T) {
	r, _ := peopleRig(t, "English")
	before := r.session(t)
	startBefore, instrBefore, listBefore := toJSON(mustCall(t, before, "session_start", map[string]any{})), before.InitializeResult().Instructions, listJSON(t, before)
	mustCall(t, before, "memory_write", map[string]any{"op": "write", "path": "me/who-is-speaking.md", "base_rev": 0, "body": peopleText})
	after := r.session(t)
	if got := toJSON(mustCall(t, after, "session_start", map[string]any{})); got != startBefore {
		t.Errorf("session_start changed with the page:\n%s\n%s", startBefore, got)
	}
	if got := after.InitializeResult().Instructions; got != instrBefore || strings.Contains(got, "who is speaking") {
		t.Errorf("instructions: %q", got)
	}
	if got := listJSON(t, after); got != listBefore {
		t.Error("the tool list changed")
	}
}

func TestPeopleOnHandsOverThePageOrAHint(t *testing.T) {
	r, st := peopleRig(t, "English")
	if err := st.SetOn(ctx, "people", true); err != nil {
		t.Fatal(err)
	}
	s := r.session(t)
	// no page: one short hint, no text
	p, _ := mustCall(t, s, "session_start", map[string]any{})["people"].(map[string]any)
	if p == nil || p["text"] != nil || !strings.Contains(p["hint"].(string), "me/who-is-speaking") || len(p["hint"].(string)) > 200 {
		t.Fatalf("without the page: %v", p)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "me/who-is-speaking.md", "base_rev": 0, "body": "---\nx: y\n---\n" + peopleText})
	p = mustCall(t, s, "session_start", map[string]any{})["people"].(map[string]any)
	if p["page"] != "me/who-is-speaking.md" || p["hint"] != nil || !strings.Contains(p["text"].(string), "Alice: chemistry") || strings.Contains(p["text"].(string), "x: y") {
		t.Fatalf("with the page: %v", p)
	}
	ins := r.session(t).InitializeResult().Instructions
	if !strings.Contains(ins, "who are you") || !strings.Contains(ins, "about") {
		t.Errorf("instructions: %q", ins)
	}
}

func TestPeopleTextIsCutLikeTheKeepRules(t *testing.T) {
	r, st := peopleRig(t, "English")
	if err := st.SetOn(ctx, "people", true); err != nil {
		t.Fatal(err)
	}
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "me/who-is-speaking.md", "base_rev": 0, "body": "# Who\n\n" + strings.Repeat("word ", 600)})
	text := mustCall(t, s, "session_start", map[string]any{})["people"].(map[string]any)["text"].(string)
	if n := len(strings.Fields(text)); n != keepTextWords+1 || !strings.HasSuffix(text, "[…]") { // the first 400 words, then the mark
		t.Errorf("%d words: %.60q", n, text)
	}
}

func TestPeopleItalianPage(t *testing.T) {
	r, st := peopleRig(t, "Italian")
	if err := st.SetOn(ctx, "people", true); err != nil {
		t.Fatal(err)
	}
	s := r.session(t)
	if h := mustCall(t, s, "session_start", map[string]any{})["people"].(map[string]any)["hint"].(string); !strings.Contains(h, "io/chi-parla") {
		t.Errorf("hint: %q", h)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "io/chi-parla.md", "base_rev": 0, "body": "# Chi parla\n\nAlice: chimica, l'università; le sue pagine sono in persone/alice/.\n"})
	p := mustCall(t, s, "session_start", map[string]any{})["people"].(map[string]any)
	if p["page"] != "io/chi-parla.md" || !strings.Contains(p["text"].(string), "chimica") {
		t.Errorf("people: %v", p)
	}
}

// A cloud client's session start hands over what the owner's own does, as it does for the keep page, and the
// instruction is told to both; the upkeep is not told.
func TestPeopleReachesLimitedClientsAsKeepDoes(t *testing.T) {
	var st *features.Store
	r, cloud, local, up := cloudRigWith(t, func(c *Config) {
		d, err := db.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		if st, err = features.New(ctx, d); err != nil {
			t.Fatal(err)
		}
		st.Registry = features.Registry
		c.Features = st
		// before the sessions connect: the instructions are sent on connecting
		if err := st.SetOn(ctx, "people", true); err != nil {
			t.Fatal(err)
		}
	})
	mustCall(t, r.session(t), "memory_write", map[string]any{"op": "write", "path": "me/what-not-to-keep.md", "base_rev": 0, "body": keepRules})
	mustCall(t, r.session(t), "memory_write", map[string]any{"op": "write", "path": "me/who-is-speaking.md", "base_rev": 0, "body": peopleText})
	for who, s := range map[string]*sdk.ClientSession{"cloud": cloud, "local": local} {
		out := mustCall(t, s, "session_start", map[string]any{})
		if out["keep"] == nil || out["people"] == nil {
			t.Errorf("%s: keep %v, people %v", who, out["keep"], out["people"])
		}
	}
	for who, s := range map[string]*sdk.ClientSession{"cloud": cloud, "local": local} {
		if !strings.Contains(s.InitializeResult().Instructions, "who are you") {
			t.Errorf("the %s client is not told the instruction", who)
		}
	}
	if strings.Contains(up.InitializeResult().Instructions, "who are you") {
		t.Error("the upkeep is told the instruction")
	}
}

func TestPeopleIsListedBySettingsGetAndSaysWhatItIsNot(t *testing.T) {
	r, st := peopleRig(t, "English")
	v := mustCall(t, r.session(t), "settings_get", map[string]any{"key": "features"})["value"].(map[string]any)["people"].(map[string]any)
	if v["on"] != false || !strings.Contains(v["line"].(string), "hides nothing") {
		t.Fatalf("people: %v", v)
	}
	if on, _ := st.Enabled(ctx); on.Has("people") {
		t.Fatal("on by default")
	}
}

// A fact saved while people is on goes to the page named by `about`; what `remember` is not told about falls back as it
// always did (a name in the text, the nearest page, the inbox), so the instruction has the assistant name the person's page.
func TestRememberAboutAPersonsPageStaysOffTheOwnersPage(t *testing.T) {
	r, _ := peopleRig(t, "English")
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "me/profile.md", "base_rev": 0, "body": "# Profile\n\nThe owner.\n"})
	got := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "text": "Has an exam on organic chemistry in June", "about": "people/alice"})
	if got["remembered"] != "people/alice.md" {
		t.Fatalf("remember: %v", got)
	}
	if d, _ := r.store.Get(ctx, "me/profile.md"); strings.Contains(d.Body, "exam") {
		t.Error("the fact reached the owner's page")
	}
}

func TestPeopleEntryOfTheRegistry(t *testing.T) {
	for _, f := range features.Registry {
		if f.Name != "people" {
			continue
		}
		for _, w := range []string{"hides nothing", "apart"} {
			if !strings.Contains(f.Line, w) {
				t.Errorf("line lacks %q: %s", w, f.Line)
			}
		}
		for _, w := range []string{"who are you", "save nothing personal", "about", "Skills are for everyone"} {
			if !strings.Contains(f.Instruction, w) {
				t.Errorf("instruction lacks %q", w)
			}
		}
		if len(f.Instruction) > 900 {
			t.Errorf("instruction is %d bytes: every session pays for it", len(f.Instruction))
		}
		return
	}
	t.Fatal("people is not registered")
}

// The people who share an account share it on the web and the phone too, so a client narrowed there is told how to behave;
// the upkeep and the tokens talk to nobody and are not.
func TestPeopleInstructionReachesACloudClientAndOnlyIt(t *testing.T) {
	r, _ := peopleRig(t, "English")
	const says = "Work out who is speaking"
	on := features.Set("people,otherwise")
	for who, p := range map[string]*policy{"owner": nil, "phone, read only": composed[scopeKey{levelRead, true}], "phone, inbox": composed[scopeKey{levelInbox, true}]} {
		if got := r.srv.instructionsWith(p, on); !strings.Contains(got, says) {
			t.Errorf("%s is not told: %q", who, got)
		}
	}
	if got := r.srv.instructionsWith(composed[scopeKey{levelInbox, true}], on); strings.Contains(got, "While otherwise is on") {
		t.Errorf("a cloud client is told of otherwise: %q", got)
	}
	if got, plain := r.srv.instructionsWith(composed[scopeKey{levelInbox, true}], features.Set("otherwise")), r.srv.instructionsFor(composed[scopeKey{levelInbox, true}]); got != plain {
		t.Errorf("with people off a cloud client's instructions changed: %q", got)
	}
	for who, p := range map[string]*policy{"cloud token": cloudPolicy, "upkeep": upkeepPolicy, "ingest": ingestPolicy} {
		if got := r.srv.instructionsWith(p, on); strings.Contains(got, says) {
			t.Errorf("%s is told: %q", who, got)
		}
	}
}
