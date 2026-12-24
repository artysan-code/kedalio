package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"kedalio/protocol"
)

// A client's scope is how much of the connector it may use: read < inbox < full. Every tool declares, next to its
// schema, how its calls are classified (tool.scope: the discriminator argument and the level of each of its values), and
// everything a caller narrower than the owner may do is derived from those declarations once, at init: which tools a
// caller sees and may call (cloudMay, upkeepMay, the composed policies), and what a call needs. A new tool or a new op
// that nobody classified is refused at run time and fails scope_test.go.

type level byte

const (
	levelRead  level = iota + 1 // reads everything the owner may read
	levelInbox                  // and leaves facts in the inbox (memory_write remember, append to the inbox)
	levelFull                   // and does everything the owner's client does
)

func (l level) String() string {
	switch l {
	case levelRead:
		return "read"
	case levelInbox:
		return "inbox"
	case levelFull:
		return "full"
	}
	return "unknown"
}

// ParseScope is the level a stored scope names; false for anything that is not one of the three.
func ParseScope(s string) (level, bool) {
	switch s {
	case "read":
		return levelRead, true
	case "inbox":
		return levelInbox, true
	case "full":
		return levelFull, true
	}
	return 0, false
}

// scope is how a tool's calls are classified.
type scope struct {
	// disc is the argument that picks the operation; empty for a tool that does one thing, at level flat.
	disc string
	ops  map[string]level
	flat level
	// of reads the operation the way the executor's own decode does, and a level the arguments raise it to (0: none).
	// Reading it from the decoded struct, not from the generic argument map, is what keeps a key written in another case
	// (OP) from being classified as one operation and run as another.
	of func(raw []byte) (op string, raised level, err error)
}

// flat is a tool without an operation to choose.
func flat(l level) scope { return scope{flat: l} }

// by is a tool whose operation is the argument disc; get reads it from the struct the executor decodes. raise, when
// given, lifts an operation that depends on another argument (memory_write append: only the inbox is below full).
func by[T any](disc string, ops map[string]level, get func(T) string, raise ...func(T) level) scope {
	return scope{disc: disc, ops: ops, of: func(raw []byte) (string, level, error) {
		var v T
		if err := json.Unmarshal(raw, &v); err != nil {
			return "", 0, err
		}
		var r level
		for _, f := range raise {
			r = max(r, f(v))
		}
		return get(v), r, nil
	}}
}

// levelOf is what a call needs. ok is false for an operation nobody classified (and for arguments that do not decode:
// the executor would refuse them, and a narrowed caller must not get further than that).
func (sc scope) levelOf(raw []byte) (op string, l level, ok bool) {
	if sc.of == nil {
		return "", sc.flat, sc.flat != 0
	}
	op, raised, err := sc.of(raw)
	if err != nil {
		return "", 0, false
	}
	l = sc.ops[op]
	return op, max(l, raised), l != 0
}

// lowest is the least a caller needs to call the tool at all: its cheapest operation.
func (sc scope) lowest() level {
	if sc.of == nil {
		return sc.flat
	}
	var m level
	for _, l := range sc.ops {
		if m == 0 || l < m {
			m = l
		}
	}
	return m
}

// scopeKey names a composed policy: a level, on a client that is cloud (remote) or local.
type scopeKey struct {
	level  level
	remote bool
}

var (
	// catalog is every tool the connector can offer, by name, as declared: the one source cloudMay, upkeepMay and the
	// composed policies are derived from. Set by init, because the tools' closures name the policies.
	catalog map[string]*tool
	// composed are the policies of every scope on every kind of client, nil for the owner's own (full, local)
	composed            map[scopeKey]*policy
	cloudMay, upkeepMay map[string]bool
)

// declaredTools are the tools as declared, apart from any running server.
func declaredTools() map[string]*tool {
	s := &Server{}
	out := map[string]*tool{}
	for _, group := range [][]*tool{s.memoryTools(), s.sourceTools(), s.taskTools(),
		{s.sessionStartTool(), s.projectsLinkTool(), s.settingsGetTool(), s.settingsSetTool()},
		{s.upkeepTool()}} {
		for _, t := range group {
			out[t.name] = t
		}
	}
	return out
}

func init() {
	catalog = declaredTools()
	cloudMay, upkeepMay = map[string]bool{}, map[string]bool{}
	for name, t := range catalog {
		if t.cloud {
			cloudMay[name] = true
		}
		if t.upkeep {
			upkeepMay[name] = true
		}
	}
	composed = map[scopeKey]*policy{}
	for _, l := range []level{levelRead, levelInbox, levelFull} {
		for _, remote := range []bool{false, true} {
			if l == levelFull && !remote {
				continue
			}
			composed[scopeKey{l, remote}] = compose(l, remote)
		}
	}
	cloudPolicy = composed[scopeKey{levelFull, true}]
	cloudPolicy.uses = "a cloud client uses " + cloudMayList
	upkeepPolicy = &policy{who: "the upkeep token", may: upkeepMay, uses: "the upkeep uses " + upkeepMayList, level: levelFull,
		write: (*Server).upkeepWrite}
	ingestPolicy = &policy{who: "an ingest token", may: map[string]bool{protocol.ToolMemorySources: true, protocol.ToolMemoryWrite: true},
		uses: ingestMayList, level: levelFull, ownAuthor: true, waits: true, write: (*Server).ingestWrite, source: (*Server).ingestSource}
	tokenPolicies = map[string]*policy{"cloud": cloudPolicy, IngestPolicy: ingestPolicy}
}

// compose is the policy of a client at a level: it may call the tools that have an operation at or below the level, and
// a cloud client also only those a cloud client may call. What a client at full keeps in the memory is there at once: a
// local one's on any page, a cloud one's on the web's own pages (web). What any other leaves waits for the owner.
func compose(l level, remote bool) *policy {
	p := &policy{level: l, may: map[string]bool{}, ownAuthor: true, waits: true, web: remote && l == levelFull, local: !remote}
	var names []string
	for name, t := range catalog {
		if t.scope.lowest() <= l && (!remote || t.cloud) {
			p.may[name] = true
			names = append(names, name)
		}
	}
	slices.Sort(names)
	p.who = "a client with scope " + l.String()
	if remote {
		p.who = "a cloud client"
		if l != levelFull {
			p.who += " with scope " + l.String()
		}
	}
	p.uses = p.who + " uses " + strings.Join(names, ", ")
	p.write = (*Server).cloudWrite
	p.task = func(_ *Server, _ context.Context, q protocol.TasksSave) error { return cloudTask(q) }
	return p
}

// needsLevel is the refusal of a call whose operation is above the caller's scope, or that nobody classified; for the
// upkeep, also of one that names a page of the web.
func (p *policy) needsLevel(t *tool, raw []byte) []issue {
	if p == upkeepPolicy {
		if no := webKeptFrom(raw); no != nil {
			return no
		}
	}
	op, l, ok := t.scope.levelOf(raw)
	what := t.name
	if op != "" {
		what += " " + op
	}
	switch {
	case !ok:
		return []issue{{"(call)", what + " is not classified, so it is refused", "use another call; the owner can run it from a local client"}}
	case l > p.level:
		return []issue{{"(call)", fmt.Sprintf("%s needs scope %s: this client has %s", what, l, p.level),
			"leave it to the owner; they can raise the client's scope on the server (kedalio-core clients scope <id> " + l.String() + ")"}}
	}
	return nil
}
