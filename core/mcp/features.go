package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"kedalio/core/features"
	"kedalio/protocol"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Feature switches (core/features): a tool or an argument marked with a feature is in the tool list, and a feature's
// sentence is in the instructions, only while the owner has it on. Memory, tasks and projects are never gated.

// gated marks an argument as belonging to a feature.
func gated(feature string, p prop) prop { p.feature = feature; return p }

// enabled is the features that are on now; when the switches cannot be read none is (a feature is never on by accident).
func (s *Server) enabled(ctx context.Context) features.Set {
	if s.cfg.Features == nil {
		return ""
	}
	set, err := s.cfg.Features.Enabled(ctx)
	if err != nil {
		slog.Warn("feature switches unreadable, all treated as off", "err", err)
		return ""
	}
	return set
}

type builtKey struct {
	p, told *policy // whose tools, and whose instructions
	set     features.Set
}

// serverFor is the SDK server for a caller under a policy (nil: the owner's own) with these features on, built when first
// asked for. A policy this server does not know is served like the owner's own, as it always was;
// the upkeep is one, so it sees the owner's tools, but it is not told the features' sentences: it talks to nobody.
func (s *Server) serverFor(p *policy, set features.Set) *sdk.Server {
	told := p
	if p != nil && !s.known[p] {
		p = nil
	}
	if told != upkeepPolicy {
		told = p
	}
	k := builtKey{p, told, set}
	if v, ok := s.built.Load(k); ok {
		return v.(*sdk.Server)
	}
	impl := &sdk.Implementation{Name: "kedalio-core", Title: s.identity(), Version: s.cfg.Version}
	srv := sdk.NewServer(impl, &sdk.ServerOptions{Instructions: s.instructionsWith(told, set)})
	srv.AddReceivingMiddleware(retired, s.unlisted)
	for _, t := range s.order {
		if p != nil && !p.may[t.name] || t.feature != "" && !set.Has(t.feature) {
			continue
		}
		s.add(srv, t, set)
	}
	v, _ := s.built.LoadOrStore(k, srv)
	return v.(*sdk.Server)
}

// unlisted leaves memory_upkeep out of the tools list of a core that was given no upkeep token: no upkeep agent can run
// there, and the tool's text would weigh on every conversation of a client that loads them all. A call to it still works.
func (s *Server) unlisted(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		res, err := next(ctx, method, req)
		if l, ok := res.(*sdk.ListToolsResult); ok && err == nil && s.cfg.Upkeep != nil && s.cfg.UpkeepToken == "" {
			l.Tools = slices.DeleteFunc(slices.Clone(l.Tools), func(t *sdk.Tool) bool { return t.Name == protocol.ToolMemoryUpkeep })
		}
		return res, err
	}
}

// instructionsWith is instructionsFor and the sentence of each feature that is on; only the owner's own client is told
// them all: the others may lack the tool a sentence names, and need not learn what is on. A cloud client and one signed in
// at a smaller scope are told those marked Cloud, since the people who share an account share it there too.
func (s *Server) instructionsWith(p *policy, set features.Set) string {
	text := s.instructionsFor(p)
	if set == "" || s.cfg.Features == nil || !aPersons(p) {
		return text
	}
	for _, f := range s.cfg.Features.Features() {
		if f.Instruction != "" && set.Has(f.Name) && (p == nil || f.Cloud) {
			text += " " + f.Instruction
		}
	}
	return text
}

// aPersons says whether someone talks through this client: the owner's own (nil), or one signed in at any scope, in the
// cloud or not. The upkeep and an ingest token talk to nobody.
func aPersons(p *policy) bool {
	if p == nil {
		return true
	}
	for _, c := range composed {
		if c == p {
			return true
		}
	}
	return false
}

// without is the schema with the arguments of features that are off left out.
func (sc schema) without(set features.Set) schema {
	if !sc.hasGated() {
		return sc
	}
	var out schema
	for _, p := range sc.props {
		if p.feature == "" || set.Has(p.feature) {
			out.props = append(out.props, p)
		}
	}
	for _, r := range sc.required {
		if slices.ContainsFunc(out.props, func(p prop) bool { return p.name == r }) {
			out.required = append(out.required, r)
		}
	}
	return out
}

func (sc schema) hasGated() bool {
	return slices.ContainsFunc(sc.props, func(p prop) bool { return p.feature != "" })
}

// featureOff refuses a call of a tool, or with an argument, whose feature is off now: a session whose tool list was built
// before the owner turned the feature off may still make it.
func featureOff(t *tool, args map[string]any, set features.Set) error {
	if t.feature != "" && !set.Has(t.feature) {
		return offRefusal("(call)", t.feature)
	}
	for _, p := range t.schema.props {
		if _, given := args[p.name]; given && p.feature != "" && !set.Has(p.feature) {
			return offRefusal(p.name, p.feature)
		}
	}
	return nil
}

func offRefusal(field, feature string) error {
	return refusal(field, "the feature "+feature+" is off", "the owner turns it on with settings_set key features, value {\""+feature+"\": true}; leave it out otherwise")
}

// featuresShape is the shape of the `features` setting.
const featuresShape = "{<feature>: true|false, ...}: the owner's switches for optional features; read it to see each one's line"

// featuresSetting is the `features` setting: read as {name: {on, line}}, written from {name: bool}, all or none.
func (s *Server) featuresSetting(ctx context.Context, value json.RawMessage) (any, error) {
	if s.policyOf(ctx) != nil {
		return nil, refusal("key", "features is the owner's setting", "leave it to the owner's own client")
	}
	st := s.cfg.Features
	if st == nil {
		return nil, refusal("key", "this core has no feature switches", "nothing to set")
	}
	if value != nil {
		var v map[string]json.RawMessage
		if err := strictDecode(value, &v); err != nil {
			return nil, refusal("value", err.Error(), "give "+featuresShape)
		}
		changes := map[string]bool{}
		for _, n := range slices.Sorted(maps.Keys(v)) {
			var on bool
			if err := strictDecode(v[n], &on); err != nil || string(v[n]) == "null" {
				return nil, refusal("value."+n, "not true or false", "give true or false")
			}
			changes[n] = on
		}
		for n := range changes {
			if !slices.ContainsFunc(st.Features(), func(f features.Feature) bool { return f.Name == n }) {
				var names []string
				for _, f := range st.Features() {
					names = append(names, f.Name)
				}
				fix := "this core has no optional feature yet"
				if len(names) > 0 {
					fix = "use one of: " + strings.Join(names, ", ")
				}
				return nil, refusal("value."+n, fmt.Sprintf("no feature %q", n), fix)
			}
		}
		if err := st.SetMany(ctx, changes); err != nil {
			return nil, err
		}
	}
	set, err := st.Enabled(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]any{}
	for _, f := range st.Features() {
		out[f.Name] = map[string]any{"on": set.Has(f.Name), "line": f.Line}
	}
	return map[string]any{"key": keyFeatures, "value": out}, nil
}
