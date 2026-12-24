// Package recalleval scores recall answers against a file of questions: where each expected page came back, and
// the totals per mode. It reads no database and no clock, so the same answers always score the same; the runner
// (cmd/kedalio-recall-eval) is what asks the memory.
package recalleval

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The two ways memory_recall answers.
const (
	ModeRecall = "recall"
	ModeSearch = "search"
)

// Question is one line of the questions file.
type Question struct {
	Q string `json:"q"`
	// Expect are the pages the answer should hold.
	Expect []string `json:"expect"`
	// Not are pages that were noise in a past answer and must not come back.
	Not []string `json:"not,omitempty"`
	// Mode limits the question to one mode (recall or search); empty runs it in every mode asked for.
	Mode string `json:"mode,omitempty"`
	// Kind says what the question is about, so a change can be judged on the questions it is meant for: KindUpdate,
	// KindTime, KindNone or empty. A KindNone question has an empty Expect.
	Kind string `json:"kind,omitempty"`
	// Answer are words copied from the pages, any one of which answers the question: the run then says whether the text
	// the client was handed holds one (Outcome.Shown), not only whether the page came back.
	Answer []string `json:"answer,omitempty"`
}

// The kinds of question.
const (
	// KindUpdate: the answer changed over time and the current one is expected.
	KindUpdate = "update"
	// KindTime: the question asks about a moment or a period.
	KindTime = "time"
	// KindNone: the memory holds no answer, so nothing should be returned as one. It is totalled apart (NoneTotals)
	// and left out of Totals, so adding such questions moves no hit rate or MRR.
	KindNone = "none"
)

// ParseQuestions reads {"questions": [{q, expect, not?, mode?, kind?}]}, the format of the archived harness.
func ParseQuestions(raw []byte) ([]Question, error) {
	var f struct {
		Questions []Question `json:"questions"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("not a {questions:[{q, expect:[…]}]} file: %w", err)
	}
	if len(f.Questions) == 0 {
		return nil, errors.New("the file has no questions")
	}
	for i, q := range f.Questions {
		switch {
		case q.Q == "" || q.Expect == nil:
			return nil, fmt.Errorf("question %d lacks q or expect", i+1)
		case q.Mode != "" && q.Mode != ModeRecall && q.Mode != ModeSearch:
			return nil, fmt.Errorf("question %d: mode %q is neither %s nor %s", i+1, q.Mode, ModeRecall, ModeSearch)
		case q.Kind != "" && q.Kind != KindUpdate && q.Kind != KindTime && q.Kind != KindNone:
			return nil, fmt.Errorf("question %d: kind %q is not %s, %s or %s", i+1, q.Kind, KindUpdate, KindTime, KindNone)
		case q.Kind == KindNone && len(q.Expect) > 0:
			return nil, fmt.Errorf("question %d: a %s question expects no page", i+1, KindNone)
		}
	}
	return f.Questions, nil
}

// Modes are the modes q runs in when the run asks for want (recall, search or both).
func Modes(q Question, want string) []string {
	all := []string{ModeRecall, ModeSearch}
	if want != "both" {
		all = []string{want}
	}
	if q.Mode == "" {
		return all
	}
	if slices.Contains(all, q.Mode) {
		return []string{q.Mode}
	}
	return nil
}

// Answer is the part of an answer the eval reads, as paths in the order the answer gave them. For recall, Pages are
// the pages in full and Related the ones beside them; for search, Pages are the results in order. Nearest are the
// pages recall hands over as a last resort when it found nothing relevant: they count after the others.
type Answer struct {
	Pages   []string `json:"pages"`
	Related []string `json:"related,omitempty"`
	Nearest []string `json:"nearest,omitempty"`
	// Text is every text the client was handed (bodies, passages, citations), joined.
	Text string `json:"-"`
	// Chars is how long the answer was as sent, in characters: what it cost the client's context.
	Chars int `json:"-"`
}

// Found says where one expected page sits: In is "pages", "related", "nearest" or "" when absent, Rank its 1-based place over
// the whole answer (0 when absent).
type Found struct {
	Path string `json:"path"`
	In   string `json:"in,omitempty"`
	Rank int    `json:"rank"`
}

// Outcome is the result of one question in one mode.
type Outcome struct {
	Q     string  `json:"q"`
	Mode  string  `json:"mode"`
	Kind  string  `json:"kind,omitempty"`
	Found []Found `json:"found"`
	// Returned are, for a KindNone question, the pages the answer gave (in full or related; the nearest fallback is
	// not an answer). None returned is a pass.
	Returned []string `json:"returned,omitempty"`
	// Noise are the `not` pages that came back.
	Noise []string `json:"noise,omitempty"`
	// Shown says whether the text the client was handed holds the words of the answer; nil when the question gives none.
	Shown *bool `json:"shown,omitempty"`
	// Chars is the length of the answer as sent.
	Chars int `json:"chars,omitempty"`
	// Err is why the question could not be asked; an errored question is left out of the totals' rates.
	Err string `json:"error,omitempty"`
}

// Score places q's expected pages in a: the order is the pages in full, the related ones, then the nearest, counted
// from 1.
func Score(q Question, mode string, a Answer) Outcome {
	type slot struct{ path, in string }
	var order []slot
	for _, p := range a.Pages {
		order = append(order, slot{p, "pages"})
	}
	for _, p := range a.Related {
		order = append(order, slot{p, "related"})
	}
	for _, p := range a.Nearest {
		order = append(order, slot{p, "nearest"})
	}
	at := func(path string) int {
		return slices.IndexFunc(order, func(s slot) bool { return s.path == path })
	}
	out := Outcome{Q: q.Q, Mode: mode, Kind: q.Kind, Found: []Found{}, Chars: a.Chars}
	if q.Kind == KindNone {
		out.Returned = append(append(out.Returned, a.Pages...), a.Related...)
	}
	for _, path := range q.Expect {
		f := Found{Path: path}
		if i := at(path); i >= 0 {
			f.In, f.Rank = order[i].in, i+1
		}
		out.Found = append(out.Found, f)
	}
	for _, path := range q.Not {
		if at(path) >= 0 {
			out.Noise = append(out.Noise, path)
		}
	}
	if len(q.Answer) > 0 {
		text := oneLine(a.Text)
		shown := slices.ContainsFunc(q.Answer, func(w string) bool { return strings.Contains(text, oneLine(w)) })
		out.Shown = &shown
	}
	return out
}

// oneLine is s with every run of white space as one space: an answer may be broken over two lines on its page.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Totals are what the eval reports for one mode.
type Totals struct {
	// Count is the questions asked, Errors those that failed.
	Count  int `json:"count"`
	Errors int `json:"errors"`
	// HitRate is the expected pages found anywhere, over all expected pages.
	HitRate float64 `json:"hit_rate"`
	// MRR is the mean over questions of 1 / rank of the first expected page found (0 when none).
	MRR float64 `json:"mrr"`
	// Rank1Share is the share of questions whose best expected page is the first of the answer.
	Rank1Share float64 `json:"rank1_share"`
	// Noise counts the returned pages that a question lists in `not`.
	Noise int `json:"noise"`
	// Answers is how many questions give the words of their answer, Shown the share of them whose text held one: a page
	// cut before its answer is a hit and is not shown.
	Answers int     `json:"answers,omitempty"`
	Shown   float64 `json:"shown,omitempty"`
	// Chars is the mean length of the answers as sent: a change that shows more is weighed against what it costs.
	Chars int `json:"chars,omitempty"`
}

// TotalsOf sums the outcomes of one mode.
func TotalsOf(outcomes []Outcome) Totals {
	var expected, hit, noise, first1, ok, answers, shown, chars int
	var rr float64
	outcomes = slices.DeleteFunc(slices.Clone(outcomes), func(o Outcome) bool { return o.Kind == KindNone })
	for _, o := range outcomes {
		if o.Err != "" {
			continue
		}
		ok++
		best := 0
		for _, f := range o.Found {
			expected++
			if f.Rank > 0 {
				hit++
				if best == 0 || f.Rank < best {
					best = f.Rank
				}
			}
		}
		if best > 0 {
			rr += 1 / float64(best)
		}
		if best == 1 {
			first1++
		}
		noise += len(o.Noise)
		chars += o.Chars
		if o.Shown != nil {
			answers++
			if *o.Shown {
				shown++
			}
		}
	}
	t := Totals{Count: len(outcomes), Errors: len(outcomes) - ok, Noise: noise, Answers: answers}
	if answers > 0 {
		t.Shown = float64(shown) / float64(answers)
	}
	if expected > 0 {
		t.HitRate = float64(hit) / float64(expected)
	}
	if ok > 0 {
		t.Chars = chars / ok
		t.MRR = rr / float64(ok)
		t.Rank1Share = float64(first1) / float64(ok)
	}
	return t
}

// ByMode groups the outcomes' totals by mode.
func ByMode(outcomes []Outcome) map[string]Totals {
	groups := map[string][]Outcome{}
	for _, o := range outcomes {
		if o.Kind != KindNone {
			groups[o.Mode] = append(groups[o.Mode], o)
		}
	}
	out := map[string]Totals{}
	for m, g := range groups {
		out[m] = TotalsOf(g)
	}
	return out
}

// ByKind groups the totals of the questions that have a kind other than KindNone, by kind and then by mode. Nil when
// there are none, so a file without kinds reports nothing more.
func ByKind(outcomes []Outcome) map[string]map[string]Totals {
	var out map[string]map[string]Totals
	for _, k := range []string{KindUpdate, KindTime} {
		var of []Outcome
		for _, o := range outcomes {
			if o.Kind == k {
				of = append(of, o)
			}
		}
		if len(of) == 0 {
			continue
		}
		if out == nil {
			out = map[string]map[string]Totals{}
		}
		out[k] = ByMode(of)
	}
	return out
}

// NoneTotals are what the eval reports for the KindNone questions of one mode.
type NoneTotals struct {
	Count  int `json:"count"`
	Errors int `json:"errors"`
	// Passed are the questions that returned no page as an answer, Answered those that returned at least one.
	Passed   int `json:"passed"`
	Answered int `json:"answered"`
}

// NoneByMode totals the KindNone outcomes by mode; nil when there are none.
func NoneByMode(outcomes []Outcome) map[string]NoneTotals {
	var out map[string]NoneTotals
	for _, o := range outcomes {
		if o.Kind != KindNone {
			continue
		}
		if out == nil {
			out = map[string]NoneTotals{}
		}
		t := out[o.Mode]
		t.Count++
		switch {
		case o.Err != "":
			t.Errors++
		case len(o.Returned) == 0:
			t.Passed++
		default:
			t.Answered++
		}
		out[o.Mode] = t
	}
	return out
}
