package mcp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/db"
	"kedalio/core/features"
	"kedalio/core/projects"
)

// fakeFeatures are two switches that gate a whole tool and an argument of an existing tool, one with an instruction.
var fakeFeatures = []features.Feature{
	{Name: "gtool", Line: "adds the fake_tool tool", Instruction: "Fake instruction: use fake_tool."},
	{Name: "garg", Line: "adds the zz argument to settings_get"},
}

// featureRig is a rig with a store of the fake switches, and the fake tool and argument declared the way a feature does.
func featureRig(t *testing.T, declare bool) (*rig, *features.Store) {
	t.Helper()
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	st, err := features.New(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	st.Registry = fakeFeatures
	if err := projects.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	r := newRigWith(t, nil, func(c *Config) { c.Features = st; c.Ops = &Ops{Projects: projects.New(d)} })
	if declare {
		r.srv.order = append(r.srv.order, &tool{
			name: "fake_tool", description: "a fake", kind: read, scope: flat(levelRead), feature: "gtool", schema: object(nil),
			run: func(context.Context, []byte) (any, error) { return map[string]any{"fake": true}, nil },
		})
		r.srv.tools["fake_tool"] = r.srv.order[len(r.srv.order)-1]
		g := r.srv.tools["settings_get"]
		g.schema.props = append(slices.Clone(g.schema.props), gated("garg", str("zz")))
	}
	return r, st
}

func listFeatured(t *testing.T, r *rig) (names []string, hasZZ bool, instr string) {
	t.Helper()
	s, err := r.connect(t, testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
		if tl.Name == "settings_get" {
			b, _ := json.Marshal(tl.InputSchema)
			hasZZ = strings.Contains(string(b), `"zz"`)
		}
	}
	return names, hasZZ, s.InitializeResult().Instructions
}

func TestSwitchedOffFeaturesChangeNothingInTheListOrTheInstructions(t *testing.T) {
	base, _ := featureRig(t, false)
	off, _ := featureRig(t, true)
	if !slices.Equal(goldenList(t, base.session(t)), goldenList(t, off.session(t))) {
		t.Fatal("tools/list differs with every feature off")
	}
	if a, b := base.session(t).InitializeResult().Instructions, off.session(t).InitializeResult().Instructions; a != b {
		t.Fatalf("instructions differ with every feature off:\n%s\n%s", a, b)
	}
}

func TestSwitchedOnFeaturesAppearAndDisappear(t *testing.T) {
	r, st := featureRig(t, true)
	offNames, _, offInstr := listFeatured(t, r)
	if slices.Contains(offNames, "fake_tool") {
		t.Fatal("the tool shows while off")
	}
	if err := st.SetOn(ctx, "gtool", true); err != nil {
		t.Fatal(err)
	}
	names, zz, instr := listFeatured(t, r)
	if !slices.Contains(names, "fake_tool") || zz || !strings.HasSuffix(instr, " Fake instruction: use fake_tool.") {
		t.Fatalf("gtool on: names %v zz %v instr %q", names, zz, instr)
	}
	if err := st.SetOn(ctx, "garg", true); err != nil {
		t.Fatal(err)
	}
	if _, zz, _ = listFeatured(t, r); !zz {
		t.Fatal("the argument is missing while on")
	}
	if err := st.SetMany(ctx, map[string]bool{"gtool": false, "garg": false}); err != nil {
		t.Fatal(err)
	}
	names, zz, instr = listFeatured(t, r)
	if slices.Contains(names, "fake_tool") || zz || instr != offInstr {
		t.Fatalf("all off again: %v %v %q", names, zz, instr)
	}
}

func TestACallOfAFeatureThatIsOffIsRefused(t *testing.T) {
	r, st := featureRig(t, true)
	s := r.session(t) // its tool list was built with everything off
	// the server of a request is chosen by the switches as they are then: a tool that is off is unknown to it
	if res, err := s.CallTool(ctx, &sdk.CallToolParams{Name: "fake_tool"}); err == nil && !res.IsError {
		t.Fatal("fake_tool served while off")
	}
	out, failed := call(t, s, "settings_get", map[string]any{"zz": "x"})
	if !failed || !strings.Contains(out["errors"].([]any)[0].(map[string]any)["fix"].(string), "settings_set key features") {
		t.Fatalf("zz while off: failed %v out %v", failed, out)
	}
	// the dispatcher refuses a gated tool too, should a request reach it
	if err := featureOff(r.srv.tools["fake_tool"], nil, ""); err == nil {
		t.Fatal("dispatch would serve fake_tool while off")
	}
	if err := st.SetMany(ctx, map[string]bool{"gtool": true, "garg": true}); err != nil {
		t.Fatal(err)
	}
	// a session whose list was built before the switch may call it now
	if out, failed := call(t, s, "fake_tool", nil); failed || out["fake"] != true {
		t.Fatalf("fake_tool on: %v %v", out, failed)
	}
	if _, failed := call(t, s, "settings_get", map[string]any{"zz": "x"}); failed {
		t.Fatal("zz refused while on")
	}
	// and one whose list had it may not once the owner turns it off
	if err := st.SetOn(ctx, "gtool", false); err != nil {
		t.Fatal(err)
	}
	if res, err := s.CallTool(ctx, &sdk.CallToolParams{Name: "fake_tool"}); err == nil && !res.IsError {
		t.Fatal("fake_tool served after being turned off")
	}
}

func TestTheFeaturesSettingRoundTrips(t *testing.T) {
	r, st := featureRig(t, true)
	s := r.session(t)
	got := mustCall(t, s, "settings_get", map[string]any{"key": "features"})
	v := got["value"].(map[string]any)
	if got["key"] != "features" || len(v) != 2 || v["gtool"].(map[string]any)["on"] != false || v["gtool"].(map[string]any)["line"] != "adds the fake_tool tool" {
		t.Fatalf("read: %v", got)
	}
	got = mustCall(t, s, "settings_set", map[string]any{"key": "features", "value": map[string]any{"gtool": true}})
	if got["value"].(map[string]any)["gtool"].(map[string]any)["on"] != true {
		t.Fatalf("set: %v", got)
	}
	if on, _ := st.Enabled(ctx); !on.Has("gtool") || on.Has("garg") {
		t.Fatalf("enabled %q", on)
	}
	// strict and all or nothing
	for _, bad := range []map[string]any{{"nope": true}, {"garg": "yes"}, {"garg": nil}, {"garg": true, "nope": true}} {
		if _, failed := call(t, s, "settings_set", map[string]any{"key": "features", "value": bad}); !failed {
			t.Fatalf("accepted %v", bad)
		}
	}
	if on, _ := st.Enabled(ctx); on != "gtool" {
		t.Fatalf("a refused change left %q", on)
	}
	if keys := mustCall(t, s, "settings_get", nil)["keys"].(map[string]any); keys["features"] == nil {
		t.Fatalf("keys: %v", keys)
	}
}

func TestANarrowedClientCannotTurnFeaturesOnOrSeeThemListed(t *testing.T) {
	var st *features.Store
	r, _, _, up := cloudRigWith(t, func(c *Config) {
		withCloudToken(c)
		d, err := db.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		if st, err = features.New(ctx, d); err != nil {
			t.Fatal(err)
		}
		st.Registry = fakeFeatures
		c.Features = st
	})
	cloud := tokenSession(t, r)
	set := map[string]any{"key": "features", "value": map[string]any{"gtool": true}}
	refused := func(who string, s *sdk.ClientSession, name string, args map[string]any) {
		t.Helper()
		if res, err := s.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args}); err == nil && !res.IsError {
			t.Fatalf("%s: %s %v was served", who, name, args)
		}
	}
	for who, s := range map[string]*sdk.ClientSession{"cloud": cloud, "upkeep": up} {
		refused(who, s, "settings_set", set)
		refused(who, s, "settings_get", map[string]any{"key": "features"})
	}
	if keys := mustCall(t, cloud, "settings_get", nil)["keys"].(map[string]any); keys["features"] != nil {
		t.Fatal("cloud client is told of the features key")
	}
	if on, _ := st.Enabled(ctx); on != "" {
		t.Fatalf("enabled %q", on)
	}
}

// With the switches wired and every feature off, each caller's list is still what the goldens pin.
func TestToolsListGoldenHoldsWithTheSwitchesWired(t *testing.T) {
	r, web, local, up := cloudRigWith(t, func(c *Config) {
		withCloudToken(c)
		d, err := db.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		st, err := features.New(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		st.Registry = fakeFeatures
		c.Features = st
	})
	checkGolden(t, "tools_list_cloud.golden.json", goldenList(t, tokenSession(t, r)))
	checkGolden(t, "tools_list_local.golden.json", goldenList(t, web))
	checkGolden(t, "tools_list_local.golden.json", goldenList(t, local))
	checkGolden(t, "tools_list_upkeep.golden.json", goldenList(t, up))
	checkGolden(t, "tools_list_owner.golden.json", goldenList(t, r.session(t)))
}

// A sentence a feature adds to the instructions is for the owner's own client only: the cloud client, the upkeep and the
// ingest token are not told of a tool they may not call, nor that the feature is on.
func TestAFeatureInstructionIsToldOnlyToTheOwnersOwnClient(t *testing.T) {
	r, _ := featureRig(t, true)
	on := features.Set("gtool")
	if got := r.srv.instructionsWith(nil, on); !strings.Contains(got, "Fake instruction") {
		t.Fatalf("the owner is not told: %q", got)
	}
	for who, p := range map[string]*policy{"cloud": cloudPolicy, "upkeep": upkeepPolicy, "ingest": ingestPolicy} {
		if got := r.srv.instructionsWith(p, on); strings.Contains(got, "Fake instruction") {
			t.Fatalf("%s is told %q", who, got)
		}
	}
}
