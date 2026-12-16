package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/protocol"
)

// mapCaller answers memory_list what=graph and what=activity with invented data in the shape of the contract and
// counts what was asked: the tool itself belongs to another change, so the page is tested against this stand-in.
type mapCaller struct {
	Caller
	mu       sync.Mutex
	graph    string // the raw answer, or ""
	err      error  // the answer to the graph call, when set
	activity []Activity
	calls    []protocol.MemoryList
	recalls  int
}

func (m *mapCaller) Call(ctx context.Context, tool string, args any) (json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch a := args.(type) {
	case protocol.MemoryList:
		switch a.What {
		case "graph":
			m.calls = append(m.calls, a)
			if m.err != nil {
				return nil, m.err
			}
			return json.RawMessage(m.graph), nil
		case "activity":
			return json.Marshal(map[string]any{"activity": m.activity})
		}
	case protocol.MemoryRecall:
		m.recalls++
		return json.RawMessage(`{"results":[{"path":"projects/invoices.md","title":"App fatture"},{"title":"A document with no page"},{"path":"people/alice.md","title":"Alice"}]}`), nil
	}
	return m.Caller.Call(ctx, tool, args)
}

const mapSample = `{"nodes":[["projects/invoices.md","App fatture","2026-12-16",3],["projects/postgres.md","Postgres","2026-12-10",2],
["people/alice.md","Alice","2026-11-02",1],["people/bob.md","<img src=x onerror=alert(1)>","2026-11-03",1],["garden.md","Orto","2026-10-01",0]],
"links":[[0,1],[0,2],[1,3],[0,1],[0,9],[2,2]],"total":5,"more":false}`

func mapServer(t *testing.T, m *mapCaller) *pageServer {
	t.Helper()
	r := startCore(t)
	m.Caller = r.c
	r.c = m
	r.Caps.Graph = true
	p := newPage(t, fixtureHub(r))
	p.enter()
	return p
}

func TestCapsSeeTheGraphChoice(t *testing.T) {
	tool := func(what ...string) []*sdk.Tool {
		return []*sdk.Tool{{Name: "memory_list", InputSchema: map[string]any{"properties": map[string]any{"what": map[string]any{"enum": what}}}}}
	}
	if !capsOf(tool("due", "graph")).Graph {
		t.Error("graph in the enum is not seen")
	}
	if capsOf(tool("due", "activity")).Graph {
		t.Error("graph seen where the core does not list it")
	}
}

func TestReaderGraphDecodesTheContract(t *testing.T) {
	m := &mapCaller{graph: mapSample}
	r := &Reader{c: m, Caps: Caps{Graph: true}}
	g, err := r.Graph(context.Background(), "projects")
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Nodes) != 5 || g.Nodes[0] != (GNode{Path: "projects/invoices.md", Title: "App fatture", Updated: "2026-12-16", Degree: 3}) {
		t.Errorf("nodes: %+v", g.Nodes)
	}
	// a link to a node that is not there, a link to itself and a repeated link are not kept
	if len(g.Links) != 3 || g.Total != 5 || g.More {
		t.Errorf("links %v total %d more %v", g.Links, g.Total, g.More)
	}
	if len(m.calls) != 1 || m.calls[0].What != "graph" || m.calls[0].Folder != "projects" {
		t.Errorf("the call: %+v", m.calls)
	}
}

func TestReaderGraphRefusesWhatItCannotTrust(t *testing.T) {
	r := &Reader{Caps: Caps{}}
	if _, err := r.Graph(context.Background(), ""); err != ErrTooOld {
		t.Errorf("a core without the choice: %v", err)
	}
	r.Caps.Graph = true
	for name, raw := range map[string]string{
		"a short row":  `{"nodes":[["a.md","A"]],"links":[]}`,
		"a bad degree": `{"nodes":[["a.md","A","2026-01-01","x"]],"links":[]}`,
		"no path":      `{"nodes":[["","A","2026-01-01",1]],"links":[]}`,
		"not json":     `nope`,
	} {
		r.c = &mapCaller{graph: raw}
		if _, err := r.Graph(context.Background(), ""); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	r.c = &mapCaller{graph: `{}`}
	if _, err := r.Graph(context.Background(), strings.Repeat("x", maxPath+1)); err == nil {
		t.Error("a folder too long went to the core")
	}
}

func TestMapScreenListsTheAreasAsRealLinks(t *testing.T) {
	m := &mapCaller{graph: mapSample}
	p := mapServer(t, m)
	b := p.get("/map").Body.String()
	for _, want := range []string{`data-state="ready"`, `id="map-canvas"`, `href="` + p.base + `/page?path=projects%2Finvoices.md"`, "App fatture", "Postgres", `data-k="map.loading"`} {
		if !strings.Contains(b, want) {
			t.Errorf("missing %q in\n%s", want, b)
		}
	}
	if strings.Contains(b, "<img src=x") {
		t.Errorf("a title became markup:\n%s", b)
	}
	if strings.Contains(b, "style=") || strings.Contains(b, "<script>") {
		t.Errorf("inline style or script:\n%s", b)
	}
}

func TestMapScreenStates(t *testing.T) {
	cases := []struct {
		name  string
		m     *mapCaller
		state string
		want  string
	}{
		{"no pages", &mapCaller{graph: `{"nodes":[],"links":[],"total":0,"more":false}`}, "empty", "Nothing here yet"},
		{"no links", &mapCaller{graph: `{"nodes":[["a.md","A","2026-01-01",0],["b/c.md","C","2026-01-02",0]],"links":[],"total":2}`}, "ready", `data-nolinks="true"`},
		{"more", &mapCaller{graph: `{"nodes":[["a.md","A","2026-01-01",1],["b.md","B","2026-01-02",1]],"links":[[0,1]],"total":900,"more":true}`}, "ready", "the 2 most linked of 900"},
		{"needs full", &mapCaller{err: fmt.Errorf("%w: what: this is the owner's reading", ErrNeedsFull)}, "needs-full", ""},
		{"too old", &mapCaller{err: ErrTooOld}, "too-old", ""},
		{"slow", &mapCaller{err: context.DeadlineExceeded}, "slow", ""},
		{"error", &mapCaller{err: &Refusal{Message: "the store is closed"}}, "error", "the store is closed"},
	}
	for _, c := range cases {
		p := mapServer(t, c.m)
		w := p.get("/map")
		b := w.Body.String()
		if !strings.Contains(b, `data-state="`+c.state+`"`) || !strings.Contains(b, c.want) {
			t.Errorf("%s: want state %s and %q in\n%s", c.name, c.state, c.want, b)
		}
		if c.state != "ready" && strings.Contains(b, `id="map-canvas"`) {
			t.Errorf("%s: a canvas where there is nothing to draw", c.name)
		}
	}
}

func TestMapScreenOfAnOldCore(t *testing.T) {
	r := startCore(t)
	r.Caps = Caps{} // a core before the graph tool
	p := newPage(t, fixtureHub(r))
	p.enter()
	for _, path := range []string{"/map", "/map/data"} {
		if b := p.get(path).Body.String(); !strings.Contains(b, "too-old") {
			t.Errorf("%s of a core without the graph:\n%s", path, b)
		}
	}
}

func TestMapDataIsTheCompactGraph(t *testing.T) {
	m := &mapCaller{graph: mapSample}
	p := mapServer(t, m)
	w := p.get("/map/data")
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content type %q", ct)
	}
	var out struct {
		Status string
		Nodes  [][]any
		Links  [][]int
		Total  int
		More   bool
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err, w.Body.String())
	}
	if out.Status != "ready" || len(out.Nodes) != 5 || len(out.Links) != 3 || out.Total != 5 {
		t.Errorf("%+v", out)
	}
	if out.Nodes[0][0] != "projects/invoices.md" || out.Nodes[0][3].(float64) != 3 {
		t.Errorf("a node: %v", out.Nodes[0])
	}
}

func TestMapReadsTheGraphOnceForThePageAndItsData(t *testing.T) {
	m := &mapCaller{graph: mapSample}
	p := mapServer(t, m)
	p.get("/map")
	p.get("/map/data")
	p.get("/map/data")
	if len(m.calls) != 1 {
		t.Errorf("%d reads of the graph for one opening", len(m.calls))
	}
	p.now = func() time.Time { return time.Now().Add(graphTTL + time.Second) }
	p.get("/map/data")
	if len(m.calls) != 2 {
		t.Errorf("an old graph was not read again: %d reads", len(m.calls))
	}
	p.get("/map/data?folder=projects")
	if len(m.calls) != 3 || m.calls[2].Folder != "projects" {
		t.Errorf("a folder is its own reading: %+v", m.calls)
	}
}

func TestMapDataSearchKeepsOnlyPages(t *testing.T) {
	m := &mapCaller{graph: mapSample}
	p := mapServer(t, m)
	var out struct {
		Status string
		Hits   []string
	}
	json.Unmarshal(p.get("/map/data?q="+url.QueryEscape("fatture")).Body.Bytes(), &out)
	if out.Status != "ready" || len(out.Hits) != 2 || out.Hits[0] != "projects/invoices.md" {
		t.Errorf("hits: %+v", out)
	}
	if len(m.calls) != 0 {
		t.Error("a search read the whole graph")
	}
	for _, q := range []string{"", strings.Repeat("x", maxQuery+1)} {
		out.Status = ""
		json.Unmarshal(p.get("/map/data?q="+url.QueryEscape(q)).Body.Bytes(), &out)
		if q != "" && out.Status != "error" {
			t.Errorf("a query of %d characters: %+v", len(q), out)
		}
	}
}

func TestMapEventsAreTheTouchedPagesSinceACursor(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	at := func(s int) string { return now.Add(time.Duration(s) * time.Second).Format(time.RFC3339) }
	m := &mapCaller{graph: mapSample, activity: []Activity{
		{At: at(-1), By: "oauth:Claude Code", Tool: "memory_read", Paths: []string{"projects/invoices.md"}, Outcome: "ok"},
		{At: at(-2), By: "oauth:ChatGPT", Tool: "memory_write", Op: "edit", Paths: []string{"people/alice.md"}, Outcome: "ok"},
		{At: at(-3), By: "oauth:Kedalio page", Tool: "memory_read", Paths: []string{"garden.md"}, Outcome: "ok"},
		{At: at(-4), By: "oauth:Claude Code", Tool: "memory_read", Paths: []string{"garden.md"}, Outcome: "refused"},
		{At: at(-5), By: "oauth:Claude Code", Tool: "memory_recall", Op: "search", Outcome: "ok"},
		{At: at(-90), By: "oauth:Claude Code", Tool: "memory_read", Paths: []string{"projects/postgres.md"}, Outcome: "ok"},
	}}
	p := mapServer(t, m)
	type ev struct{ Path, Kind, By string }
	var out struct {
		Status string
		Cursor int64
		Events []ev
	}
	get := func(q string) {
		out.Events, out.Cursor, out.Status = nil, 0, ""
		json.Unmarshal(p.get("/map/events"+q).Body.Bytes(), &out)
	}
	get("")
	if out.Status != "ready" || len(out.Events) != 0 || out.Cursor != now.Add(-time.Second).Unix() {
		t.Errorf("the first answer is where things stand, with no old pulses: %+v", out)
	}
	get("?since=" + fmt.Sprint(now.Add(-2*time.Second).Unix()))
	want := []ev{{"projects/invoices.md", "read", "Claude Code"}, {"people/alice.md", "write", "ChatGPT"}}
	if fmt.Sprint(out.Events) != fmt.Sprint(want) {
		t.Errorf("events %v, want %v", out.Events, want)
	}
	for _, bad := range []string{"?since=abc", "?since=-4", "?since=99999999999999999999"} {
		get(bad)
		if out.Status != "ready" || len(out.Events) != 0 {
			t.Errorf("%s: %+v", bad, out)
		}
	}
	get("?since=" + fmt.Sprint(now.Unix()+100))
	if len(out.Events) != 0 || out.Cursor != now.Unix()+100 {
		t.Errorf("a cursor in the future is kept as it is: %+v", out)
	}
}

func TestMapOnlyReadsAndNeverChoosesATool(t *testing.T) {
	m := &mapCaller{graph: mapSample}
	rec := &recorder{Caller: m}
	r := startCore(t)
	m.Caller = r.c
	r.c = rec
	r.Caps.Graph = true
	p := newPage(t, fixtureHub(r))
	p.enter()
	for _, path := range []string{"/map", "/map/data", "/map/data?folder=" + url.QueryEscape(`x","what":"due`), "/map/data?q=" + url.QueryEscape(`"},{"op":"write"`),
		"/map/events", "/map/events?since=7"} {
		p.get(path)
	}
	for _, c := range rec.tools {
		if c != "memory_list" && c != "memory_recall" {
			t.Errorf("the map called %s", c)
		}
	}
	for _, a := range rec.args {
		if strings.Contains(a, `"op":"write"`) {
			t.Errorf("browser input chose an operation: %s", a)
		}
	}
}

func TestMapWordsAreInBothLanguages(t *testing.T) {
	n := 0
	for k, w := range cat {
		if strings.HasPrefix(k, "map.") {
			n++
			if w[0] == "" || w[1] == "" {
				t.Errorf("%s has no %v", k, w)
			}
		}
	}
	if n < 20 {
		t.Errorf("only %d words of the map", n)
	}
}

// demoGraph is an invented memory of n pages in the contract's compact shape: about a dozen areas of different sizes,
// most links inside an area, a few well-linked pages in each, a few pages at the top. Nobody and nothing real is in it.
func demoGraph(n int, seed int64) string {
	rng := rand.New(rand.NewSource(seed))
	areas := []string{"progetti", "persone", "clienti", "viaggi", "orto", "casa", "finanze", "salute", "idee", "letture", "riunioni", "strumenti"}
	weight := []int{22, 14, 12, 9, 8, 8, 7, 6, 5, 4, 3, 2}
	nouns := []string{"Fatture", "Preventivo", "Backup", "Ricetta", "Itinerario", "Contratto", "Pomodori", "Bolletta", "Appunti", "Libro", "Riunione", "Script", "Piano", "Archivio", "Budget", "Visita", "Idea", "Checklist"}
	adjs := []string{"di marzo", "nuovo", "vecchio", "per Torino", "con Alice", "con Bruno", "interno", "urgente", "in sospeso", "annuale", "di prova", "condiviso"}
	pick := func(w []int) int {
		t := 0
		for _, x := range w {
			t += x
		}
		r := rng.Intn(t)
		for i, x := range w {
			if r < x {
				return i
			}
			r -= x
		}
		return 0
	}
	type node struct {
		path, title, day string
		area             int
	}
	nodes := make([]node, n)
	for i := range nodes {
		a := pick(weight)
		title := fmt.Sprintf("%s %s %d", nouns[rng.Intn(len(nouns))], adjs[rng.Intn(len(adjs))], i)
		slug := strings.NewReplacer(" ", "-").Replace(strings.ToLower(title))
		path := areas[a] + "/" + slug + ".md"
		if rng.Intn(100) < 4 {
			path, a = slug+".md", len(areas)
		}
		nodes[i] = node{path, title, fmt.Sprintf("2026-%02d-%02d", 9+rng.Intn(4), 1+rng.Intn(28)), a}
	}
	// preferential links: a page already linked is more likely to be linked again
	pool := make([][]int, len(areas)+1)
	var all []int
	seen := map[[2]int]bool{}
	var links [][2]int
	deg := make([]int, n)
	for i := range nodes {
		a := nodes[i].area
		pool[a] = append(pool[a], i)
		all = append(all, i)
		for k := 0; k < 1+rng.Intn(3); k++ {
			src := pool[a]
			if rng.Intn(100) < 14 || len(src) < 3 {
				src = all
			}
			j := src[rng.Intn(len(src))]
			if j == i || seen[[2]int{i, j}] || seen[[2]int{j, i}] {
				continue
			}
			seen[[2]int{i, j}] = true
			links = append(links, [2]int{i, j})
			deg[i]++
			deg[j]++
			pool[nodes[j].area] = append(pool[nodes[j].area], j)
			all = append(all, j)
		}
	}
	rows := make([][4]any, n)
	for i, x := range nodes {
		rows[i] = [4]any{x.path, x.title, x.day, deg[i]}
	}
	b, _ := json.Marshal(map[string]any{"nodes": rows, "links": links, "total": n, "more": false})
	return string(b)
}

func TestDemoGraphHasTheContractsShape(t *testing.T) {
	for _, n := range []int{600, 2000, 5000} {
		r := &Reader{c: &mapCaller{graph: demoGraph(n, 1)}, Caps: Caps{Graph: true}}
		g, err := r.Graph(context.Background(), "")
		if err != nil || len(g.Nodes) != n || len(g.Links) < n {
			t.Fatalf("%d: %v nodes %d links %d", n, err, len(g.Nodes), len(g.Links))
		}
	}
}

// demoCaller answers the map like a core with the tool would, with an invented memory of KEDALIO_MAP_NODES pages; the
// activity is read from the file KEDALIO_MAP_LOG (a JSON list of lines) each time, so a script can make an assistant «read».
type demoCaller struct {
	Caller
	graph, log string
}

func (d demoCaller) Call(ctx context.Context, tool string, args any) (json.RawMessage, error) {
	if a, ok := args.(protocol.MemoryList); ok {
		switch a.What {
		case "graph":
			return json.RawMessage(d.graph), nil
		case "activity":
			var rows []Activity
			if b, err := os.ReadFile(d.log); err == nil {
				json.Unmarshal(b, &rows)
			}
			return json.Marshal(map[string]any{"activity": rows})
		}
	}
	if _, ok := args.(protocol.MemoryRecall); ok {
		return json.RawMessage(`{"results":[]}`), nil
	}
	return d.Caller.Call(ctx, tool, args)
}

// TestMapDemo serves the page over an invented memory until KEDALIO_MAP_STOP exists, for the browser scripts that
// measure and record it: KEDALIO_MAP_DEMO=<file the address is written to>, KEDALIO_MAP_NODES, KEDALIO_MAP_LANG.
func TestMapDemo(t *testing.T) {
	out := os.Getenv("KEDALIO_MAP_DEMO")
	if out == "" {
		t.Skip("set KEDALIO_MAP_DEMO to serve the map over invented data")
	}
	n, _ := strconv.Atoi(os.Getenv("KEDALIO_MAP_NODES"))
	if n <= 0 {
		n = 2000
	}
	r := startCore(t)
	r.c = demoCaller{Caller: r.c, graph: demoGraph(n, 7), log: out + ".log"}
	r.Caps.Graph, r.Caps.Activity = true, true
	lang := os.Getenv("KEDALIO_MAP_LANG")
	srv, err := New(Options{Hub: fixtureHub(r), Lang: lang})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go srv.Serve(ctx)
	if err := os.WriteFile(out, []byte("http://"+srv.Addr()+srv.Base()+"/map"), 0o600); err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(out + ".stop"); err == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func TestMapEventsKeepOnlyPagesOfTheMapAndAcceptTheOwner(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	at := func(s int) string { return now.Add(time.Duration(s) * time.Second).Format(time.RFC3339) }
	m := &mapCaller{graph: mapSample, activity: []Activity{
		{At: at(-1), By: "oauth:Claude Code", Tool: "memory_read", Paths: []string{"not/on/the/map.md", "garden.md"}, Outcome: "ok"},
		// locally every author is the owner, the page's own reads included: accepted, shown as a pulse like any other
		{At: at(-2), By: "owner", Tool: "memory_read", Paths: []string{"people/alice.md"}, Outcome: "ok"},
	}}
	p := mapServer(t, m)
	var out struct {
		Events []struct{ Path, By string }
	}
	json.Unmarshal(p.get("/map/events?since="+fmt.Sprint(now.Add(-5*time.Second).Unix())).Body.Bytes(), &out)
	if len(out.Events) != 2 || out.Events[0].Path != "garden.md" || out.Events[1].Path != "people/alice.md" {
		t.Errorf("events: %+v", out.Events)
	}
}

func TestReaderGraphRefusesTooManyLinks(t *testing.T) {
	raw := `{"nodes":[["a.md","A","2026-01-01",1],["b.md","B","2026-01-01",1]],"links":[` + strings.Repeat("[0,1],", maxLinks) + `[1,0]],"total":2}`
	r := &Reader{c: &mapCaller{graph: raw}, Caps: Caps{Graph: true}}
	_, err := r.Graph(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "too large for this page") {
		t.Fatalf("err: %v", err)
	}
	p := mapServer(t, &mapCaller{graph: raw})
	var out struct{ Status string }
	json.Unmarshal(p.get("/map/data").Body.Bytes(), &out)
	if out.Status != "error" {
		t.Errorf("status %q", out.Status)
	}
}
