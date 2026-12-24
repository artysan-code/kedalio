package mcp

import (
	"context"
	"strings"

	"kedalio/protocol"
)

// policy is what a caller narrower than the owner may do: the tools it may call, and the limits inside the two tools
// that write (memory_write's ops and paths, tasks_save's fields). The owner's token and the local OAuth clients have
// none: they may do everything. One place decides which policy a call has (policyOf), so a new kind of caller is a new
// value here, not another if-chain in the handler and the tools.
type policy struct {
	// who is the caller as a refusal names it: «the upkeep token»
	who string
	may map[string]bool
	// uses is the refusal's advice when a tool is not in may: what the caller may call instead
	uses string
	// ownAuthor: the task book records the call's writes under the caller (s.by), not under the book's own author
	ownAuthor bool
	// level is the most an operation may need (scope.go); waits: what the caller leaves in the memory waits in the
	// inbox for the owner, marked as its own (remember, append to the inbox), and the nightly upkeep does not place it
	level level
	waits bool
	// web: a cloud client at full, which writes for real on the web's own pages (cloud.go)
	web bool
	// local: an OAuth client that redirects only to this computer (set by compose); no token's policy is local
	local bool
	// write and task, when set, judge memory_write and tasks_save before they run: nil lets everything through
	write func(s *Server, ctx context.Context, a protocol.MemoryWrite) error
	// source judges memory_sources before it runs (ingest only: the other policies may call it whole or not at all)
	source func(s *Server, ctx context.Context, a protocol.MemorySources) error
	task   func(s *Server, ctx context.Context, q protocol.TasksSave) error
}

// The policies are composed once, by init (scope.go), from what the tools declare.
var upkeepPolicy, cloudPolicy, ingestPolicy *policy

// tokenPolicies are the policies a named token (Config.Named) may be bound to, by the name the operator gives on the
// command line. The only place that maps a name to a policy. The short tool list (Server.servers) and the inbox's mark
// (policy.waits) follow the policy too.
var tokenPolicies map[string]*policy

// A «calendar» token (the feed of due tasks, identity.LookupCalendar) is deliberately not here: it is found by Named but
// maps to no policy, so authorized refuses it with 401 and it never reaches a tool.

// KnownPolicy is whether name is a policy a named token can be bound to.
func KnownPolicy(name string) bool { return tokenPolicies[name] != nil }

const (
	// namedPrefix starts a named token's text; namedAuthorPrefix starts its author
	namedPrefix       = "kdl_"
	namedAuthorPrefix = "token:"
)

type policyKey struct{}

// policyOf is the policy of the caller behind a request, nil for the owner and the local clients. The tokens come
// first: the upkeep token is never an OAuth token, and a named token carries its own policy, which may be cloud too.
func (s *Server) policyOf(ctx context.Context) *policy {
	switch by := s.by(ctx); {
	case by == upkeepAuthor:
		return upkeepPolicy
	case ctx.Value(policyKey{}) != nil:
		return ctx.Value(policyKey{}).(*policy)
	}
	return nil
}

// readsGraph is whether the caller may ask for memory_list what=graph: the owner and every local OAuth client, at any
// scope (the graph shows nothing a read-scope client cannot read page by page). Never a cloud client, the upkeep or a token.
func (p *policy) readsGraph() bool { return p == nil || p.local }

// waitsForOwner is whether what the caller leaves in the memory waits in the inbox for the owner.
func (s *Server) waitsForOwner(ctx context.Context) bool {
	p := s.policyOf(ctx)
	return p != nil && p.waits
}

// webChat is whether the caller is a person in a web chat, who writes on the web's own pages (cloud.go). A named token
// bound to «cloud» is a program with nobody talking: what it leaves goes on waiting in the inbox. A client picks its
// name, but its author always starts with «oauth:».
func (s *Server) webChat(ctx context.Context) bool {
	p := s.policyOf(ctx)
	return p != nil && p.web && !strings.HasPrefix(s.by(ctx), namedAuthorPrefix)
}

// allowed is the policy's refusal of a call to a tool, nil when it may make it.
func (p *policy) allowed(tool string) []issue {
	if p == nil || p.may[tool] {
		return nil
	}
	return []issue{{"(call)", tool + " is not for " + p.who, p.uses}}
}

// checkWrite and checkTask are the policy's judgement of a memory_write or a tasks_save, nil when it lets it through.
func (s *Server) checkWrite(ctx context.Context, a protocol.MemoryWrite) error {
	if s.by(ctx) == upkeepAuthor {
		if err := webKeptFrom(a); err != nil {
			return err
		}
	}
	if p := s.policyOf(ctx); p != nil && p.write != nil {
		return p.write(s, ctx, a)
	}
	return nil
}

func (s *Server) checkTask(ctx context.Context, q protocol.TasksSave) error {
	if p := s.policyOf(ctx); p != nil && p.task != nil {
		return p.task(s, ctx, q)
	}
	return nil
}
