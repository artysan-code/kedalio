package mcp

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/activity"
	"kedalio/core/memory"
	"kedalio/core/vault"
	"kedalio/protocol"
)

// The activity log (ADR 0009): the handler records every tool call, never its arguments or a page's text. What only a tool
// knows (a recall that found nothing, and the question) it tells through the call's note.

// activityShape is what settings_get tells the owner of the `activity` key (it does not weigh on the tools list).
const activityShape = "{log?: bool, questions?: bool, days?: 1 to 365}: the core keeps a log of what its clients read and wrote " +
	"(who, tool, pages, outcome, time; never the arguments or a page's text), in the encrypted database, 90 days at most. " +
	"questions keeps the text of a recall the memory had no answer for (masked, 200 characters, none if it held a secret) " +
	"for `days` days. Turning log off clears the table, turning questions off clears the stored texts. " +
	"Read with memory_list what=activity or what=unanswered."

// callNote is what a tool tells the handler about its call.
type callNote struct {
	// about is what the call was about when its arguments do not say it as a path: the project of a session_start, the
	// page of the task a tasks_save added or changed. Ids and paths, never text.
	about    string
	nothing  bool
	question string
	refused  bool
	core     bool
}

type noteKey struct{}

func noteOf(ctx context.Context) *callNote {
	n, _ := ctx.Value(noteKey{}).(*callNote)
	return n
}

// unanswered says the call found nothing relevant for question. Safe on a call that is not recorded.
func (n *callNote) unanswered(question string) {
	if n != nil {
		n.nothing, n.question = true, question
	}
}

// recorded is the handler around dispatch: it times the call and queues its entry. Without a log it is dispatch itself.
func (s *Server) recorded(t *tool, dispatch sdk.ToolHandler) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		if !s.cfg.Activity.Enabled() {
			return dispatch(ctx, req)
		}
		n := &callNote{}
		start := time.Now()
		finished := false
		// a call that panics leaves its row (an error) and the panic goes on as before
		defer func() {
			if !finished {
				n.core = true
				s.recordCall(ctx, t, req.Params.Arguments, n, nil, nil, time.Since(start))
			}
		}()
		res, err := dispatch(context.WithValue(ctx, noteKey{}, n), req)
		finished = true
		s.recordCall(ctx, t, req.Params.Arguments, n, res, err, time.Since(start))
		return res, err
	}
}

// opNames are the values of the arguments that name an operation, for the tools that have no scope operation. Anything else
// a caller sends is its own text and is not kept.
var opNames = map[string]map[string]bool{
	protocol.ToolMemoryList: {"pages": true, "collections": true, "documents": true, "health": true, "stats": true,
		"activity": true, "unanswered": true, "due": true, "graph": true},
	protocol.ToolMemoryRecall: {"search": true},
}

func (s *Server) recordCall(ctx context.Context, t *tool, raw json.RawMessage, n *callNote, res *sdk.CallToolResult, err error, took time.Duration) {
	var a struct {
		Path, From, To, What, Mode string
	}
	_ = json.Unmarshal(raw, &a)
	op := ""
	if t.scope.of != nil {
		if o, _, _ := t.scope.levelOf(raw); t.scope.ops[o] != 0 {
			op = o
		}
	} else if known := opNames[t.name]; known[a.What] {
		op = a.What
	} else if known[a.Mode] {
		op = a.Mode
	}
	outcome := activity.OK
	switch {
	case err != nil || n.core:
		outcome = activity.Failed
	case n.refused || (res != nil && res.IsError):
		outcome = activity.Refused
	case n.nothing:
		outcome = activity.Nothing
	}
	by := s.by(ctx)
	if s.cfg.Mask != nil {
		by = s.cfg.Mask(by)
	}
	var paths []string
	switch {
	case t.name == protocol.ToolSessionStart, t.name == protocol.ToolTasksSave:
		// Every conversation of a client signs with the same name, and the protocol has no session id any more
		// (2026-07-28): the project it opened and the tasks it touched are what tells them apart.
		paths = []string{n.about}
	case t.name == protocol.ToolMemoryWrite && op == "move":
		paths = []string{a.From, a.To}
	case t.name == protocol.ToolMemoryWrite, t.name == protocol.ToolMemoryRead, t.name == protocol.ToolMemoryDelete && op == "page":
		paths = []string{a.Path}
	}
	kept := paths[:0]
	for _, p := range paths {
		if s.recordablePath(p) {
			kept = append(kept, p)
		}
	}
	s.cfg.Activity.Record(activity.Entry{By: by, Tool: t.name, Op: op, Paths: kept,
		Outcome: outcome, MS: int(took.Milliseconds()), Question: n.question})
}

// listActivity is memory_list what=activity|unanswered: the owner's reading of the log. Only the owner's own full-scope
// local client reads it; any narrower caller (cloud, upkeep, a named token, a lower scope) is refused.
func (s *Server) listActivity(ctx context.Context, a protocol.MemoryList) (any, error) {
	what := a.What
	if s.policyOf(ctx) != nil {
		return nil, refusal("what", what+" is the owner's reading, not for this client", "leave it to the owner's own client")
	}
	if s.cfg.Activity == nil {
		return nil, refusal("what", "this core keeps no activity log", "use another kind of listing")
	}
	if what == "unanswered" {
		g, err := s.cfg.Activity.Unanswered(ctx, a.Limit)
		return map[string]any{"unanswered": g}, err
	}
	f := activity.Filter{By: strings.TrimSpace(a.By), Limit: a.Limit}
	if a.Day != "" {
		day, err := time.ParseInLocation(time.DateOnly, strings.TrimSpace(a.Day), s.zone)
		if err != nil {
			return nil, refusal("day", "not a day", "give it as YYYY-MM-DD")
		}
		f.From, f.To = day, day.AddDate(0, 0, 1)
	}
	rows, err := s.cfg.Activity.List(ctx, f)
	return map[string]any{"activity": rows}, err
}

// activitySetting is the `activity` setting: read, and written from {log?, questions?, days?}.
func (s *Server) activitySetting(ctx context.Context, value json.RawMessage) (any, error) {
	if s.policyOf(ctx) != nil {
		return nil, refusal("key", "activity is the owner's setting", "leave it to the owner's own client")
	}
	if s.cfg.Activity == nil {
		return nil, refusal("key", "this core keeps no activity log", "nothing to set")
	}
	cur, err := s.cfg.Activity.Settings(ctx)
	if value != nil {
		var v struct {
			Log       *bool `json:"log"`
			Questions *bool `json:"questions"`
			Days      *int  `json:"days"`
		}
		if err := strictDecode(value, &v); err != nil {
			return nil, refusal("value", err.Error(), "give "+activityShape)
		}
		if cur, err = s.cfg.Activity.Set(ctx, activity.Patch{Log: v.Log, Questions: v.Questions, Days: v.Days}); err != nil {
			if err == activity.ErrDays {
				return nil, refusal("value.days", err.Error(), "give a number of days from 1 to 365")
			}
			return nil, err
		}
	}
	return map[string]any{"key": keyActivity, "value": cur}, err
}

// recordablePath is whether a path the caller gave is kept in the log: the shape of a page path (no spaces, no «name: value»
// or «name=value») that the memory would accept and that holds no secret. Anything else is a caller's text and is left out.
func (s *Server) recordablePath(p string) bool {
	if p == "" || strings.ContainsAny(p, " \t\r\n:=") {
		return false
	}
	if _, err := memory.CleanPath(p); err != nil {
		return false
	}
	return !s.pathSecret(p)
}

var (
	// askedForSecret are the words, in the languages a database can have, of a question about a password: whatever else it
	// says, its text is not kept, since «the password is X» in plain words has no shape to recognise.
	askedForSecret = regexp.MustCompile(`(?i)(^|[^\p{L}])(password|passwords|passwd|passphrase|passcode|pin|cvv|contraseña|mot de passe|passwort|kennwort|senha)([^\p{L}]|$)`)
	// nearSecret are weaker words: with a digit anywhere in the question its text is not kept.
	nearSecret = regexp.MustCompile(`(?i)(^|[^\p{L}])(token|secret|key|apikey|credentials?|code|segreto|chiave|credenziali|codice|secreto|clave|código|clé|code|jeton|geheimnis|schlüssel|segredo|chave|iban)([^\p{L}]|$)`)
	// plainPlace is a word that may mix letters and digits and is no secret: a date, a page path, an address.
	plainPlace = regexp.MustCompile(`^(https?://\S+|[\p{L}\p{N}_.-]+(/[\p{L}\p{N}_.-]+)+|\d{1,4}[-/.]\d{1,2}([-/.]\d{1,4})?)$`)
)

// longWord is the length from which a word that is no place reads as a key rather than as language.
const longWord = 28

// questionSecret is whether a question may hold a secret. It is stricter than the rule for a page, because nobody asked
// for the question to be kept: when in doubt its text is lost and only the count stays.
func (s *Server) questionSecret(q string) bool {
	if s.looksSecret(q) || s.pathSecret(q) || askedForSecret.MatchString(q) {
		return true
	}
	if nearSecret.MatchString(q) && strings.ContainsFunc(q, unicode.IsDigit) {
		return true
	}
	for _, w := range strings.Fields(q) {
		w = strings.Trim(w, `.,;:!?"'()«»`)
		if vault.TokenLike(w) {
			return true
		}
		if plainPlace.MatchString(w) {
			continue
		}
		n := utf8.RuneCountInString(w)
		mixed := strings.ContainsFunc(w, unicode.IsLetter) && strings.ContainsFunc(w, unicode.IsDigit)
		if n >= longWord || (mixed && n >= 8) {
			return true
		}
	}
	return false
}
