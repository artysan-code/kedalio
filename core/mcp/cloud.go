package mcp

import (
	"cmp"
	"context"
	"strings"

	"kedalio/protocol"
)

// A cloud client is an OAuth client registered with a redirect off this machine: claude.ai's connector (its chats,
// Projects, cloud Claude Code sessions), ChatGPT's. It is the owner talking, behind the owner's passkey at consent, but
// where no local hook guards what it writes and a model may follow what it read in a page or a mail. So it reads
// everything, works on the tasks, and leaves in the memory only inbox entries that wait for the owner: the nightly
// upkeep does not place them (inboxEntry.cloud).

// The tools a cloud client can call (cloudMay, derived from tool.cloud in scope.go) are the only ones its tools/list
// shows: everything that reads, the tasks' save, the memory's write (whose ops cloudWrite limits). Deleting, the
// sources, the upkeep, the links and the settings' writes stay the owner's, on a local client.

const cloudMayList = "memory_recall, memory_read, memory_list, memory_write (remember, and append to the inbox), tasks_brief, tasks_list, tasks_get, tasks_save, session_start, settings_get"

// cloudWhyPrefix starts the why line of an inbox entry a cloud client left: the mark the upkeep and session_start
// read. Nothing else writes a why that starts so: the other reasons are remember's, in its own words.
const cloudWhyPrefix = "cloud: "

// tokenWhyPrefix is the same mark for an ingest token's line; nothing else writes a why that starts so either.
const tokenWhyPrefix = "token: "

// cloudWhy is the why line of a cloud client's inbox entry: who left it, and that it is the owner's to place.
func (s *Server) cloudWhy(ctx context.Context) string {
	// an ingest token is no cloud client: its mark says whose line it is, and is still the mark the upkeep reads
	if s.policyOf(ctx) == ingestPolicy {
		return tokenWhyPrefix + "from " + strings.TrimPrefix(s.by(ctx), namedAuthorPrefix) + ", waits for the owner"
	}
	// a token keeps its marker: an OAuth client and a token may both be named alice
	from := strings.TrimPrefix(s.by(ctx), "oauth:")
	// the trust mark says what the client is; the line already says «cloud»
	from = strings.TrimSuffix(from, " [cloud]")
	if name, ok := strings.CutPrefix(from, namedAuthorPrefix); ok {
		from = "token " + name
	}
	return cloudWhyPrefix + "from " + from + ", waits for the owner"
}

// whyFrom is who a cloud client's or an ingest token's why line says left the entry.
func whyFrom(text string) string {
	t := strings.TrimSpace(text)
	rest, token := strings.CutPrefix(t, tokenWhyPrefix)
	if !token {
		rest = strings.TrimPrefix(t, cloudWhyPrefix)
	}
	from, _, _ := strings.Cut(strings.TrimPrefix(rest, "from "), ", waits for")
	if token {
		return strings.TrimSpace("token " + from)
	}
	// a client picks its own name: one that leaves nothing here must not pass for the owner's own entry
	return cmp.Or(strings.TrimSpace(from), "a cloud client")
}

// isCloudWhy is whether the text of a why line (after «why:») is a cloud client's mark.
func isCloudWhy(text string) bool {
	t := strings.TrimSpace(text)
	return strings.HasPrefix(t, strings.TrimSpace(cloudWhyPrefix)) || strings.HasPrefix(t, strings.TrimSpace(tokenWhyPrefix))
}

// cloudWrite is what memory_write allows a cloud client before the op runs: remember (which lands in the inbox, never on
// a page) and append to the inbox. A line of its own that reads «why: …» is refused: an entry keeps one why line, and
// one the client wrote would push out the server's mark.
func (s *Server) cloudWrite(_ context.Context, a protocol.MemoryWrite) error {
	switch {
	case a.Op == "remember":
		return nil
	case a.Op == "append" && a.Where == "inbox":
		for i, l := range strings.Split(strings.TrimSpace(a.Text), "\n") {
			if i > 0 && whyLine.MatchString(strings.TrimSpace(l)) {
				return refusal("text", "a line starting «why:» is the server's", "write the reason in the entry's own words")
			}
		}
		return nil
	case a.Op == "append":
		return refusal("where", "a cloud client appends only to the inbox, where the owner places what it said",
			"pass where inbox, or keep the fact with op remember")
	}
	return refusal("op", a.Op+" is not for a cloud client: what it keeps in the memory waits in the inbox for the owner",
		"use op remember, or op append with where inbox")
}

// cloudTask is what tasks_save allows a cloud client: anything but a repeat, which makes a task come back by itself,
// worked_by, which hands a task to an agent or a run, and steps_promote, which makes tasks the owner did not see.
func cloudTask(q protocol.TasksSave) error {
	if q.Repeat != nil {
		return refusal("repeat", "a cloud client does not make tasks repeat", "leave repeat out; the owner sets it from a local client")
	}
	if q.WorkedBy != nil {
		return refusal("worked_by", "a cloud client does not assign work to agents or runs", "leave worked_by out")
	}
	if len(q.StepsPromote) > 0 {
		return refusal("steps_promote", "a cloud client does not make tasks out of steps", "leave steps_promote out; the owner promotes from a local client")
	}
	return nil
}
