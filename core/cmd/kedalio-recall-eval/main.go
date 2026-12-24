// Command kedalio-recall-eval asks a copy of the memory the questions of a file and scores what memory_recall answers
// (docs/recall-eval.md). It reads a copy of the data folder, never the folder itself: opening a database writes (the
// write-ahead log, the migrations), so core.db and kek are copied into a temporary folder that is deleted at the end.
//
// The questions go through the memory_recall tool of the connector, called in-process on its HTTP handler (no port is
// opened), so an answer is what production gives for the same query and mode, the fallback that mcp adds when recall
// finds nothing relevant included. No background work runs: no embedding lane, no neighbour refresh, no backup. The
// meaning of a query comes only from a file of stored vectors. Exit 1 only on an error, never on a miss.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"kedalio/core/db"
	"kedalio/core/features"
	"kedalio/core/instance"
	"kedalio/core/mcp"
	"kedalio/core/memory"
	"kedalio/core/memory/search"
	"kedalio/core/projects"
	"kedalio/core/recalleval"
	"kedalio/core/tasks"
	"kedalio/core/vault"
	"kedalio/protocol"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "kedalio-recall-eval:", err)
		os.Exit(1)
	}
}

type config struct {
	data, questions, vectors, mode, now, jsonOut string
	embedURL, embedModel, zone, language         string
	testdata, weights                            string
	budget, limit                                int
	makeVectors, sweep, trace, timing            bool
	// asOf is a day (YYYY-MM-DD): every question is asked of the memory as it was at the end of that day (feature asof)
	asOf string
	// asof is what openCopy fills when asOf is set: the snapshot cache, to time its cold build
	asof *asofRun
	// times collects how long each question took, when timing is set
	times *[]time.Duration
	// recallTrace is what the connector fills for each recall when trace is set
	recallTrace *memory.RecallTrace
}

func run(args []string, out io.Writer) error {
	var c config
	fs := flag.NewFlagSet("kedalio-recall-eval", flag.ContinueOnError)
	fs.StringVar(&c.testdata, "testdata", "", "a folder with memory/<page path>.md and questions.json (core/recalleval/testdata): the memory is built from it, no -data, words only, clock pinned")
	fs.StringVar(&c.weights, "weights", "", "recall weights to override, Name=value,Name=value (names: the fields of memory.RecallWeights)")
	fs.BoolVar(&c.trace, "trace", false, "say why a page came in or stayed out: the events of each recall go to the JSON, and the questions whose expected page is not first are explained in the summary")
	fs.BoolVar(&c.sweep, "sweep", false, "weight by weight: run recall with each weight at x0, x0.5 and x1.5 and print the metric deltas against the baseline (recall mode only)")
	fs.StringVar(&c.asOf, "as-of", "", "ask every question of the memory as it was at the end of this day (YYYY-MM-DD, in the copy's zone; the feature asof is on in the copy)")
	fs.BoolVar(&c.timing, "timing", false, "time the run: the cold build of the -as-of snapshot, each question warm, and the process's peak memory (VmHWM); printed, and in the JSON as timing")
	fs.StringVar(&c.data, "data", "", "a folder with core.db and kek (a restored copy, never the live folder: it is copied, not opened)")
	fs.StringVar(&c.questions, "questions", "", "questions file: {questions:[{q, expect, not?, mode?}]}")
	fs.StringVar(&c.vectors, "vectors", "", "JSON map query -> vector, the only source of meaning; none: words only")
	fs.StringVar(&c.mode, "mode", "both", "recall, search or both")
	fs.StringVar(&c.now, "now", "", "pin memory_recall's clock (RFC 3339); none: the current time")
	fs.IntVar(&c.budget, "budget", 2000, "recall budget in tokens")
	fs.IntVar(&c.limit, "limit", 10, "search limit")
	fs.StringVar(&c.jsonOut, "json", "", "write the full result as JSON to this file")
	fs.BoolVar(&c.makeVectors, "make-vectors", false, "ask the embedding server for each question's vector and write them to -vectors, then stop")
	fs.StringVar(&c.embedURL, "embed-url", "", "make-vectors: base URL of an OpenAI-compatible embeddings server")
	fs.StringVar(&c.embedModel, "embed-model", "", "the embedding model: the one the stored chunks were embedded with (required with -vectors)")
	fs.StringVar(&c.zone, "zone", "", "the time zone (IANA name); the database's own when empty")
	fs.StringVar(&c.language, "language", "", "the language (a code or name: "+memory.LanguageList()+"); the database's own when empty")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx := context.Background()
	if c.testdata != "" {
		if c.questions == "" {
			c.questions = filepath.Join(c.testdata, "questions.json")
		}
		if c.now == "" {
			c.now = "2026-11-05T00:00:00Z"
		}
	}
	if c.questions == "" {
		return errors.New("usage: kedalio-recall-eval -data <folder> -questions <file> [-vectors <file>] [-mode recall|search|both] [-now <time>] [-weights Name=value,...] [-sweep] [-json <file>]\n" +
			"       kedalio-recall-eval -testdata <folder> [-weights ...] [-sweep]\n" +
			"       kedalio-recall-eval -make-vectors -questions <file> -vectors <file> -embed-url <url> [-embed-model <name>]")
	}
	raw, err := os.ReadFile(c.questions)
	if err != nil {
		return err
	}
	qs, err := recalleval.ParseQuestions(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", c.questions, err)
	}
	if c.makeVectors {
		return makeVectors(ctx, c, qs, out)
	}
	if !slices.Contains([]string{"recall", "search", "both"}, c.mode) {
		return fmt.Errorf("-mode is recall, search or both, not %q", c.mode)
	}
	if c.data == "" && c.testdata == "" {
		return errors.New("-data is the folder with core.db and kek")
	}
	set, err := memory.ParseWeights(c.weights)
	if err != nil {
		return fmt.Errorf("-weights: %w", err)
	}
	base, err := memory.DefaultRecallWeights.With(set)
	if err != nil {
		return fmt.Errorf("-weights: %w", err)
	}
	if c.sweep {
		c.mode = recalleval.ModeRecall // search does not read the weights
	}
	var now time.Time
	if c.now != "" {
		if now, err = time.Parse(time.RFC3339, c.now); err != nil {
			return fmt.Errorf("-now: %w", err)
		}
	}
	var vecs *vectorSet
	if c.vectors != "" {
		// a model name that differs from the one the stored chunks carry would silently switch the vector side off
		if c.embedModel == "" {
			return errors.New("-vectors needs -embed-model: the model the stored chunks were embedded with")
		}
		if vecs, err = readVectors(c.vectors, c.embedModel); err != nil {
			return err
		}
	}
	tmp, err := os.MkdirTemp("", "kedalio-recall-eval-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if c.testdata != "" {
		if c.data, err = buildFixture(ctx, filepath.Join(c.testdata, "memory"), filepath.Join(tmp, "fixture")); err != nil {
			return err
		}
	}
	if c.trace {
		c.recallTrace = &memory.RecallTrace{}
	}
	// the handler reads the weights through this pointer, so a sweep changes them between runs without reopening
	w8 := base
	if c.asOf != "" {
		c.asof = &asofRun{}
	}
	var tm *Timing
	if c.timing {
		c.times = &[]time.Duration{}
		tm = &Timing{PeakBeforeKB: peakKB()}
	}
	h, closeDB, err := openCopy(ctx, c, tmp, now, vecs, &w8)
	if err != nil {
		return err
	}
	defer closeDB()

	res := Result{Vectors: "none: words only, no meaning search", Budget: c.budget, Limit: c.limit, NowPinned: !now.IsZero(),
		Totals: map[string]recalleval.Totals{}}
	if vecs != nil {
		res.Vectors = fmt.Sprintf("%s: %d vectors, model %s", filepath.Base(c.vectors), len(vecs.byText), c.embedModel)
	}
	if res.NowPinned {
		res.Now = now.UTC().Format(time.RFC3339)
	}
	res.Weights = set
	if tm != nil && c.asof != nil {
		if err := coldBuild(ctx, c, now, tm); err != nil {
			return err
		}
	}
	res.Questions = askAll(h, qs, c)
	if tm != nil {
		tm.finish(*c.times)
		res.Timing = tm
	}
	var outcomes []recalleval.Outcome
	for _, r := range res.Questions {
		outcomes = append(outcomes, r.Outcome)
	}
	res.Totals = recalleval.ByMode(outcomes)
	res.Kinds, res.None = recalleval.ByKind(outcomes), recalleval.NoneByMode(outcomes)
	if c.sweep {
		res.Sweep = sweep(base, &w8, func() []Asked { return askAll(h, qs, c) }, res.Questions)
	}
	if vecs != nil {
		res.MissingVectors = vecs.missing()
	}
	if c.jsonOut != "" {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(res); err != nil {
			return err
		}
		if err := os.WriteFile(c.jsonOut, buf.Bytes(), 0o644); err != nil {
			return err
		}
	}
	res.summary(out)
	if res.Timing != nil {
		res.Timing.print(out, c.asOf)
	}
	return nil
}

// Result is the JSON the run writes: nothing in it depends on the clock or the machine, so two runs over the same
// copy, questions and vectors are byte for byte the same.
type Result struct {
	// Vectors says where the meaning of the queries came from.
	Vectors string `json:"vectors"`
	// NowPinned says whether recall's clock was pinned to Now; if not, questions of time follow the real clock.
	NowPinned bool   `json:"now_pinned"`
	Now       string `json:"now,omitempty"`
	Budget    int    `json:"budget"`
	Limit     int    `json:"limit"`
	// Totals are per mode.
	Totals map[string]recalleval.Totals `json:"totals"`
	// Kinds are the totals of the questions of a kind (update, time), by kind and mode; None those of kind none, by mode,
	// left out of Totals.
	Kinds map[string]map[string]recalleval.Totals `json:"kinds,omitempty"`
	None  map[string]recalleval.NoneTotals        `json:"none,omitempty"`
	// Weights are the overrides of -weights; none: recall's defaults.
	Weights map[string]float64 `json:"weights,omitempty"`
	// Sweep is the weight-by-weight report (-sweep).
	Sweep []SweepRow `json:"sweep,omitempty"`
	// MissingVectors are the query texts the search asked the vectors file for and it lacked (a question of time is
	// searched without its time words): meaning was left out for them.
	MissingVectors []string `json:"missing_vectors,omitempty"`
	Questions      []Asked  `json:"questions"`
	// Timing is the -timing report; it depends on the machine, so the JSON of a run without -timing has none.
	Timing *Timing `json:"timing,omitempty"`
}

// Asked is one question in one mode: its ranks, and what the answer said about its own meaning lane.
type Asked struct {
	recalleval.Outcome
	Meaning bool     `json:"meaning"`
	Notes   []string `json:"notes,omitempty"`
	// Trace is, with -trace, what recall did with each page (recall mode only).
	Trace []memory.TraceEvent `json:"trace,omitempty"`
}

func (r Result) summary(w io.Writer) {
	fmt.Fprintf(w, "vectors: %s\n", r.Vectors)
	if r.NowPinned {
		fmt.Fprintf(w, "now: pinned to %s\n", r.Now)
	} else {
		fmt.Fprintln(w, "now: not pinned, the real clock")
	}
	modes := make([]string, 0, len(r.Totals))
	for m := range r.Totals {
		modes = append(modes, m)
	}
	sort.Strings(modes)
	for _, m := range modes {
		t := r.Totals[m]
		fmt.Fprintf(w, "%s: %d questions, %d errors, hit rate %.1f%%, MRR %.3f, rank-1 %.1f%%, noise %d\n",
			m, t.Count, t.Errors, t.HitRate*100, t.MRR, t.Rank1Share*100, t.Noise)
		if t.Answers > 0 {
			fmt.Fprintf(w, "%s: the answer itself was in the text handed over %.1f%% of %d times, %d characters an answer\n", m, t.Shown*100, t.Answers, t.Chars)
		}
	}
	for _, k := range []string{recalleval.KindUpdate, recalleval.KindTime} {
		for _, m := range modes {
			if t, ok := r.Kinds[k][m]; ok {
				fmt.Fprintf(w, "%s %s: %d questions, %d errors, hit rate %.1f%%, MRR %.3f, rank-1 %.1f%%, noise %d\n",
					k, m, t.Count, t.Errors, t.HitRate*100, t.MRR, t.Rank1Share*100, t.Noise)
			}
		}
	}
	// their own modes: a mode may hold only questions of kind none
	noneModes := make([]string, 0, len(r.None))
	for m := range r.None {
		noneModes = append(noneModes, m)
	}
	sort.Strings(noneModes)
	for _, m := range noneModes {
		t := r.None[m]
		fmt.Fprintf(w, "none %s: %d questions, %d errors, %d passed (no page returned), %d answered\n",
			m, t.Count, t.Errors, t.Passed, t.Answered)
	}
	if len(r.Weights) > 0 {
		fmt.Fprintf(w, "weights overridden: %s\n", formatWeights(r.Weights))
	}
	if len(r.Sweep) > 0 {
		sweepSummary(w, r.Sweep)
	}
	explainMisses(w, r.Questions)
	if len(r.MissingVectors) > 0 {
		fmt.Fprintf(w, "no vector for %d asked text(s), meaning left out for them: %s\n",
			len(r.MissingVectors), strings.Join(r.MissingVectors, " | "))
	}
}

// openCopy copies the data folder's database and key into tmp and opens that copy the way core/instance does, without
// its background work: no embedding lane, no neighbour refresh, no backups, no OAuth. The key and the recovery code
// are never printed. The returned handler is the connector's.
func openCopy(ctx context.Context, c config, tmp string, now time.Time, vecs *vectorSet, weights *memory.RecallWeights) (http.Handler, func(), error) {
	for _, name := range []string{"core.db", "core.db-wal", "core.db-shm", "kek"} {
		err := copyFile(filepath.Join(c.data, name), filepath.Join(tmp, name))
		if err != nil && !(errors.Is(err, os.ErrNotExist) && strings.HasPrefix(name, "core.db-")) {
			return nil, nil, fmt.Errorf("copying %s: %w", name, err)
		}
	}
	raw, err := vault.HostKey(tmp, false)
	if err != nil {
		return nil, nil, err
	}
	if raw == nil {
		return nil, nil, errors.New("the data folder has no kek: copy the instance key beside core.db")
	}
	dbKey, err := vault.DatabaseKey(raw)
	if err != nil {
		return nil, nil, err
	}
	sqldb, err := db.OpenEncrypted(filepath.Join(tmp, "core.db"), dbKey)
	if errors.Is(err, db.ErrBadKey) {
		return nil, nil, errors.New("the kek does not open core.db: it must be the key of the same instance")
	} else if err != nil {
		return nil, nil, err
	}
	ok := false
	defer func() {
		if !ok {
			sqldb.Close()
		}
	}()
	if err := vault.Migrate(ctx, sqldb); err != nil {
		return nil, nil, err
	}
	v, err := vault.Open(ctx, sqldb, tmp)
	if err != nil {
		return nil, nil, err
	}
	if v.Locked() {
		return nil, nil, errors.New("the instance is locked: it needs its recovery code, and this tool never asks for one")
	}
	// the same order as the instance: memory's tables first, then search and tasks, which keep derived tables beside them
	if err := memory.Migrate(ctx, sqldb); err != nil {
		return nil, nil, err
	}
	index, err := search.New(ctx, sqldb)
	if err != nil {
		return nil, nil, err
	}
	if err := tasks.Migrate(ctx, sqldb); err != nil {
		return nil, nil, err
	}
	// the copy's own language and zone, as the core would have them; the flags take their place when given
	language, zone, err := instance.StoredLocale(ctx, sqldb, c.language, c.zone)
	if err != nil {
		return nil, nil, err
	}
	loc, err := tasks.LoadZone(zone)
	if err != nil {
		return nil, nil, err
	}
	store := memory.New(sqldb, index)
	store.Areas = memory.LanguageNamed(language).Areas
	book := tasks.NewBook(store, sqldb, "owner", loc, "owner")
	if err := projects.Migrate(ctx, sqldb); err != nil {
		return nil, nil, err
	}
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		return nil, nil, err
	}
	cfg := mcp.Config{
		Memory: store, Search: index, Tasks: book, Ops: &mcp.Ops{Projects: projects.New(sqldb)},
		Mask: v.Mask, Token: hex.EncodeToString(token), Language: language, Zone: loc, Now: now, RecallWeights: weights, RecallTrace: c.recallTrace,
	}
	if vecs != nil {
		cfg.Embedder = vecs
	}
	if c.asof != nil {
		// the feature is on in the copy (a throwaway: the switch is written to it, never to the folder that was copied)
		feats, err := features.New(ctx, sqldb)
		if err != nil {
			return nil, nil, err
		}
		if err := feats.SetOn(ctx, "asof", true); err != nil {
			return nil, nil, err
		}
		cache, err := memory.NewAsOfCache(tmp, memory.AsOfBuild{Prepare: tasks.Migrate, Tasks: tasks.Index{Me: book.Me}})
		if err != nil {
			return nil, nil, err
		}
		cfg.Features, cfg.AsOf = feats, cache
		c.asof.cache, c.asof.store, c.asof.zone = cache, store, loc
	}
	srv, err := mcp.New(cfg)
	if err != nil {
		return nil, nil, err
	}
	ok = true
	handler := srv.Handler()
	// the request carries the in-process token; the caller never sees it
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+cfg.Token)
			handler.ServeHTTP(w, r)
		}), func() {
			if c.asof != nil {
				c.asof.cache.Close()
			}
			sqldb.Close()
		}, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// ask puts one question to the memory_recall tool, as a client's tools/call, and scores the answer. The tool is what
// answers, so its fallback (the search's nearest three when recall finds nothing relevant) is in the answer, and
// scored as «nearest» after the pages.
func ask(h http.Handler, q recalleval.Question, mode string, c config) Asked {
	args := protocol.MemoryRecall{Query: q.Q, Mode: mode, Budget: c.budget, AsOf: c.asOf}
	if mode == recalleval.ModeSearch {
		args.Limit = c.limit
	}
	if c.recallTrace != nil {
		c.recallTrace.Events = nil
	}
	began := time.Now()
	text, err := callTool(h, protocol.ToolMemoryRecall, args)
	if c.times != nil {
		*c.times = append(*c.times, time.Since(began))
	}
	if err != nil {
		return Asked{Outcome: recalleval.Outcome{Q: q.Q, Mode: mode, Found: []recalleval.Found{}, Err: err.Error()}}
	}
	var got struct {
		Pages, Related, Nearest, Results []answered
		Meaning                          bool
		Notes                            []string
	}
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		return Asked{Outcome: recalleval.Outcome{Q: q.Q, Mode: mode, Found: []recalleval.Found{}, Err: "unreadable answer: " + err.Error()}}
	}
	a := recalleval.Answer{Pages: slots(got.Pages), Related: slots(got.Related), Nearest: slots(got.Nearest)}
	if mode == recalleval.ModeSearch {
		a = recalleval.Answer{Pages: slots(got.Results)}
	}
	a.Text, a.Chars = textOf(text), utf8.RuneCountInString(text)
	asked := Asked{Outcome: recalleval.Score(q, mode, a), Meaning: got.Meaning, Notes: got.Notes}
	if c.recallTrace != nil && mode == recalleval.ModeRecall {
		asked.Trace = append([]memory.TraceEvent(nil), c.recallTrace.Events...)
	}
	return asked
}

// textOf is every text in an answer, the query it repeats and the core's own notes left out: what a client can read an
// answer in.
func textOf(answer string) string {
	var top map[string]any
	if json.Unmarshal([]byte(answer), &top) != nil {
		return ""
	}
	delete(top, "query")
	delete(top, "notes")
	var b strings.Builder
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			b.WriteString(v)
			b.WriteByte('\n')
		case []any:
			for _, x := range v {
				walk(x)
			}
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(v)) {
				walk(v[k])
			}
		}
	}
	walk(top)
	return b.String()
}

// answered is one entry of an answer: a page has a path, a document of a collection only its id.
type answered struct {
	Path     string `json:"path"`
	Document string `json:"document"`
}

// slots names each entry of an answer in its order. A document takes its place as doc:<id>, the name the index gives
// it: search's limit counts it, so leaving it out would rank the pages after it higher than the tool shows them.
func slots(r []answered) []string {
	var p []string
	for _, x := range r {
		switch {
		case x.Path != "":
			p = append(p, x.Path)
		case x.Document != "":
			p = append(p, "doc:"+x.Document)
		}
	}
	return p
}

// callTool is a tools/call on the connector's handler, in process. It returns the text of the tool's answer.
func callTool(h http.Handler, name string, args any) (string, error) {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args}})
	if err != nil {
		return "", err
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		return "", fmt.Errorf("the connector answered HTTP %d", rec.Code)
	}
	var rpc struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rpc); err != nil {
		return "", fmt.Errorf("unreadable answer: %w", err)
	}
	if rpc.Error != nil {
		return "", errors.New(rpc.Error.Message)
	}
	if len(rpc.Result.Content) == 0 {
		return "", errors.New("the tool answered nothing")
	}
	if rpc.Result.IsError {
		return "", errors.New(rpc.Result.Content[0].Text)
	}
	return rpc.Result.Content[0].Text, nil
}

// vectorSet is a search.Embedder over stored vectors: the vector of the exact text, an error for any other. A text it
// lacks is remembered, so that the run can say meaning was left out for it.
type vectorSet struct {
	model  string
	byText map[string][]float32

	mu   sync.Mutex
	miss map[string]bool
}

func readVectors(path, model string) (*vectorSet, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	v := &vectorSet{model: model, miss: map[string]bool{}}
	if err := json.Unmarshal(raw, &v.byText); err != nil {
		return nil, fmt.Errorf("%s: not a {query: [numbers]} map: %w", path, err)
	}
	for q, vec := range v.byText {
		if len(vec) == 0 {
			return nil, fmt.Errorf("%s: the vector of %q is empty", path, q)
		}
	}
	return v, nil
}

func (v *vectorSet) Model() string { return v.model }

func (v *vectorSet) Embed(_ context.Context, input []string) ([][]float32, error) {
	out := make([][]float32, len(input))
	for i, text := range input {
		vec, ok := v.byText[text]
		if !ok {
			v.mu.Lock()
			v.miss[text] = true
			v.mu.Unlock()
			return nil, fmt.Errorf("no stored vector for %q", text)
		}
		out[i] = vec
	}
	return out, nil
}

func (v *vectorSet) missing() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []string
	for t := range v.miss {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// makeVectors asks the embedding server once per question and writes the vectors file the runs read. Nothing else
// ever calls a model.
func makeVectors(ctx context.Context, c config, qs []recalleval.Question, out io.Writer) error {
	if c.vectors == "" || c.embedURL == "" || c.embedModel == "" {
		return errors.New("-make-vectors needs -vectors (the file to write), -embed-url and -embed-model")
	}
	e := search.NewOpenAIEmbedder(search.EmbedConfig{URL: c.embedURL, Model: c.embedModel})
	vecs := map[string][]float32{}
	for _, q := range qs {
		if _, done := vecs[q.Q]; done {
			continue
		}
		got, err := e.Embed(ctx, []string{q.Q})
		if err != nil {
			return fmt.Errorf("embedding %q: %w", q.Q, err)
		}
		vecs[q.Q] = got[0]
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(vecs); err != nil {
		return err
	}
	if err := os.WriteFile(c.vectors, buf.Bytes(), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "%d vectors of model %s written to %s\n", len(vecs), c.embedModel, c.vectors)
	return nil
}
