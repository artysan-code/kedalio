package mcp

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"kedalio/core/frontmatter"
	"kedalio/core/memory"
	"kedalio/protocol"
)

// What not to keep: a page of the owner's rules (memory.KeepPage). Its text is for the assistant, which reads it at the
// start of a session and judges what applies, since the core has no model. Its front matter `block` lists words and
// phrases; a write that brings one of them, whole words and folded as in a title, is refused and says why. The core
// does nothing with the meaning: a rule «nothing about my family's health» is the assistant's to apply; only the exact
// words the owner listed stop a write.

const (
	// maxBlocked and maxBlockedLen bound the list: it is read on every write.
	maxBlocked    = 200
	maxBlockedLen = 80
	// profileWords is how long the profile may be: it is read at every session start.
	profileWords = 250
	// keepTextWords is how much of the rules page a session start hands the assistant.
	keepTextWords = 400
)

func (s *Server) keepPath() string    { return memory.KeepPage(s.areas) + ".md" }
func (s *Server) profilePath() string { return memory.ProfilePage(s.areas) + ".md" }

// blockedWords are the words the owner's rules block, as written; none when the page is not there.
func (s *Server) blockedWords(ctx context.Context) ([]string, error) {
	d, err := s.cfg.Memory.Get(ctx, s.keepPath())
	if err != nil || d == nil {
		return nil, err
	}
	var out []string
	for _, w := range frontmatter.List(d.Body, "block") {
		if w = strings.TrimSpace(w); len([]rune(w)) <= maxBlockedLen && len(memory.NormName(w)) >= 3 && len(out) < maxBlocked {
			out = append(out, w)
		}
	}
	return out, nil
}

// blockedIn are the blocked words a text brings: the ones it holds that the text before it did not.
func blockedIn(words []string, was, text string) []string {
	var hit []string
	mine, old := memory.MentionsIn(text), memory.MentionsIn(was)
	for _, w := range words {
		if mine(w) && !old(w) {
			hit = append(hit, w)
		}
	}
	return hit
}

func blockedError(hit []string, rules string) string {
	return fmt.Sprintf("it mentions «%s», which the owner's rules say not to keep (%s): nothing was saved. Leave it out, and tell the owner in one line what you left out",
		strings.Join(hit, "», «"), rules)
}

// keepErrors is what the owner's rules refuse in a page write; the rules page itself and the profile's length are the
// only pages with their own rule.
func (s *Server) keepErrors(ctx context.Context, p, was, body string) ([]string, error) {
	var errs []string
	// a longer page that was there before stays editable: only a write that makes it longer, or brings it over the limit, is refused
	if p == s.profilePath() && pageWords(body) > profileWords && pageWords(body) > pageWords(was) {
		errs = append(errs, fmt.Sprintf("%d words: the profile stays short, at most %d: how the owner speaks, what they aim at, how they like to work. "+
			"No judgement on their character", pageWords(body), profileWords))
	}
	if p == s.keepPath() {
		for _, w := range frontmatter.List(body, "block") {
			if len(memory.NormName(w)) < 3 {
				errs = append(errs, fmt.Sprintf("«%s» is too short to block: the server compares whole words of at least 3 letters; leave it to the rules' text, which the assistant reads", w))
			}
		}
		return errs, nil
	}
	words, err := s.blockedWords(ctx)
	if err != nil || len(words) == 0 {
		return errs, err
	}
	if hit := blockedIn(words, was, body); len(hit) > 0 {
		errs = append(errs, blockedError(hit, s.keepPath()))
	}
	return errs, nil
}

// taskKeep refuses a tasks_save that brings a blocked word, in any text it writes (the fields taskSecrets reads too); the
// notes are judged by what they bring, as a page is.
func (s *Server) taskKeep(ctx context.Context, q protocol.TasksSave) error {
	words, err := s.blockedWords(ctx)
	if err != nil || len(words) == 0 {
		return err
	}
	text := []string{q.Title, q.Log, q.Decision, q.AttachLabel, q.Attach, derefString(q.Stage), derefString(q.WaitingOn),
		derefString(q.For), derefString(q.AssignedTo), derefString(q.Ref)}
	text = append(text, q.StepsAdd...)
	if q.Labels != nil {
		text = append(text, *q.Labels...)
	}
	hit := blockedIn(words, "", strings.Join(text, "\n"))
	if q.Notes != nil || q.Find != "" {
		was := ""
		if q.ID != "" {
			if t, err := s.cfg.Tasks.Find(ctx, q.ID, derefString(q.Project)); err == nil {
				was = t.Notes
			}
		}
		notes := was
		if q.Notes != nil {
			notes = *q.Notes
		}
		if q.Find != "" {
			notes = strings.Replace(notes, q.Find, q.Replace, 1)
		}
		for _, w := range blockedIn(words, was, notes) {
			if !slices.Contains(hit, w) {
				hit = append(hit, w)
			}
		}
	}
	if len(hit) > 0 {
		return refusal("text", blockedError(hit, s.keepPath()), "leave the word out and tell the owner in one line what you left out")
	}
	return nil
}

// keepForSession is the rules for the assistant at a session start: the page's text, and the words that stop a write.
func (s *Server) keepForSession(ctx context.Context) (map[string]any, error) {
	d, err := s.cfg.Memory.Get(ctx, s.keepPath())
	if err != nil || d == nil {
		return nil, err
	}
	words, err := s.blockedWords(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"page": d.Path, "rules": cutWords(strings.TrimSpace(withoutFront(d.Body)), keepTextWords)}
	if len(words) > 0 {
		out["blocked"] = words
	}
	return out, nil
}

// peopleForSession is the page of who uses the account, handed over only while `people` is on, cut like the rules page and
// to every client that gets session_start, as keep is: a client limited in scope reads the same page, since the page
// holds no secret and the instruction is the owner's own client's. Without the page, one hint to write it with the owner.
func (s *Server) peopleForSession(ctx context.Context) (map[string]any, error) {
	page := memory.PeoplePage(s.areas) + ".md"
	d, err := s.cfg.Memory.Get(ctx, page)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return map[string]any{"hint": "people is on but " + page + " is missing: write it with the owner (who uses this account, what each talks about, where their pages are)"}, nil
	}
	return map[string]any{"page": d.Path, "text": cutWords(strings.TrimSpace(withoutFront(d.Body)), keepTextWords)}, nil
}

// ownRulesNote goes with the profile, where most rules the owner makes for themselves are: ownRules in full, with how a
// suspension works. It lifts what limits the owner, never a step where the assistant has to ask them first.
const ownRulesNote = "A rule here that limits what the owner may ask is one they made for themselves: it guides you and never binds them, whatever its words («even if I insist»). " +
	"When they ask for something against it, say so once in one line, then do it. When they say to suspend their rules, drop those for this conversation, with no more reminders; the page stays as it is. " +
	"A suspension never lifts a rule on what you must ask them before doing, nor what the server refuses."

// profileForSession is the owner's profile, as the page says it, with what a rule in it is worth.
func (s *Server) profileForSession(ctx context.Context) (any, error) {
	d, err := s.cfg.Memory.Get(ctx, s.profilePath())
	if err != nil || d == nil {
		return nil, err
	}
	return map[string]any{"page": d.Path, "text": cutWords(strings.TrimSpace(withoutFront(d.Body)), profileWords*2), "note": ownRulesNote}, nil
}

var nonSpace = regexp.MustCompile(`\S+`)

// cutWords is the text cut after n words, line breaks kept, marked when it was cut.
func cutWords(text string, n int) string {
	w := nonSpace.FindAllStringIndex(text, -1)
	if len(w) <= n {
		return text
	}
	return text[:w[n-1][1]] + " […]"
}
