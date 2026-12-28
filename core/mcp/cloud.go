package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"kedalio/core/memory"
	"kedalio/protocol"
)

// The «cloud» policy is a named token's: a program with nobody talking. It reads everything and works on the tasks, and
// what it says for the memory waits in the inbox. (An OAuth client on the web at full is the owner and has no policy.)

// The tools a cloud token can call (cloudMay, derived from tool.cloud in scope.go) are the only ones its tools/list
// shows: everything that reads, the tasks' save, the memory's write (whose ops cloudWrite limits).

const cloudMayList = "memory_recall, memory_read, memory_list, memory_write (remember; append to the inbox), tasks_brief, tasks_list, tasks_get, tasks_save, session_start, settings_get"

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
	from = trustMarkRe.ReplaceAllString(from, "")
	if name, ok := strings.CutPrefix(from, namedAuthorPrefix); ok {
		from = "token " + name
	}
	return cloudWhyPrefix + "from " + from + ", waits for the owner"
}

var trustMarkRe = regexp.MustCompile(` \[cloud( read| inbox)?\]$`)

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

// cloudWrite is what memory_write allows a narrowed caller before the op runs: remember and append to the inbox. A line
// of its own that reads «why: …» is refused: an entry keeps one why line, and one the client wrote would push out the
// server's mark.
func (s *Server) cloudWrite(_ context.Context, a protocol.MemoryWrite) error {
	switch {
	case a.Op == "remember":
	case a.Op == "append" && a.Where == "inbox":
		for i, l := range strings.Split(strings.TrimSpace(a.Text), "\n") {
			if i > 0 && whyLine.MatchString(strings.TrimSpace(l)) {
				return refusal("text", "a line starting «why:» is the server's", "write the reason in the entry's own words")
			}
		}
	case a.Op == "append":
		return refusal("where", "a cloud client appends only to the inbox, where the owner places what it said",
			"keep the fact with op remember, or pass where inbox")
	default:
		return refusal("op", a.Op+" is not for a cloud client", "keep what was said with op remember and about")
	}
	return nil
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

// marks would open or close hidden text or a link.
var marks = strings.NewReplacer("<!--", "", "-->", "", "[[", "", "]]", "")

// fromWebWords is how a line the server writes says that its words came from outside, by the memory's language.
var fromWebWords = map[string]string{
	"en": "from the web", "it": "dal web", "es": "desde la web", "fr": "depuis le web", "de": "aus dem Web", "pt": "da web",
}

func (s *Server) fromTheWeb() string {
	return cmp.Or(fromWebWords[s.lang().Code], fromWebWords["en"])
}

// isWebPage is whether a path is a page 1.15.0 made for what a web chat said (web/….web.md). They are ordinary pages to
// whoever is at full; no fact is put on one by itself, and the upkeep, which nobody watches, is kept from them. A folder
// web/ of the owner's own is not one of these: its pages do not end in .web.
func isWebPage(path string) bool { return memory.FromTheWeb(path) }

// plainText is a text with no link and no hidden text left in it: taking a mark away can make another («<!<!----»), so
// it goes on until there is none.
func plainText(t string) string {
	t = plainLinks(t)
	for next := marks.Replace(t); next != t; next = marks.Replace(t) {
		t = next
	}
	return t
}

// capital is the text with its first letter in upper case.
func capital(t string) string {
	r, n := utf8.DecodeRuneInString(t)
	if n == 0 {
		return t
	}
	return string(unicode.ToUpper(r)) + t[n:]
}

// webKeptFrom refuses the upkeep any call that names a page of the web, to read it, write it or throw it away: it is a
// model nobody watches, and what a stranger's page got written there before must not pass through it into other pages. A name is
// judged as spelled and as the page it resolves to.
func (s *Server) webKeptFrom(ctx context.Context, raw []byte) []issue {
	var a struct{ Path, From, To, About, Folder string }
	if json.Unmarshal(raw, &a) != nil {
		return nil // the executor's to refuse
	}
	names := []string{a.Folder + "/x.web"}
	resolve, err := s.cfg.Memory.Resolver(ctx)
	if err != nil {
		return []issue{{"(call)", "the pages could not be read", "try again"}}
	}
	for _, p := range []string{a.Path, a.From, a.To, a.About} {
		if p == "" {
			continue
		}
		names = append(names, p, slugPath(p), resolve(strings.TrimSuffix(slugPath(p), ".md")))
		// a name that is no path is the executor's to refuse
		if d, err := s.find(ctx, p); err == nil && d != nil {
			names = append(names, d.Path)
		}
	}
	if slices.ContainsFunc(names, func(p string) bool { return isWebPage(p) || isWebPage(slugPath(p)) }) {
		return []issue{{"path", "the pages of what web chats said are not for the upkeep", "leave them to the owner; they are not part of a nightly job"}}
	}
	return nil
}
