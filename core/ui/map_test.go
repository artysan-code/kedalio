package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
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
	hang     bool   // the graph call waits for its context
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
			if m.hang { // a core that never answers the graph: the call ends with its context
				m.mu.Unlock()
				<-ctx.Done()
				m.mu.Lock()
				return nil, ctx.Err()
			}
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
}

// more pages than the Map takes is a Map of the best-linked ones, said to be a part, never a Map that fails; the saved
// views of the core are not pages of the owner's and are not on it
func TestReaderGraphKeepsTheBestLinkedAndLeavesOutViews(t *testing.T) {
	var nodes, links []string
	n := maxGraph + 100
	for i := 0; i < n; i++ {
		nodes = append(nodes, fmt.Sprintf(`["area/p%d.md","P%d","2026-01-01",%d]`, i, i, i%50))
		if i > 0 {
			links = append(links, fmt.Sprintf("[%d,%d]", i, i-1))
		}
	}
	nodes = append(nodes, `["views/today.md","Today","2026-01-01",9999]`, `["views/due.md","Due","2026-01-01",9999]`)
	links = append(links, fmt.Sprintf("[%d,0]", n), fmt.Sprintf("[%d,3]", n+1))
	raw := `{"nodes":[` + strings.Join(nodes, ",") + `],"links":[` + strings.Join(links, ",") + `],"total":` + strconv.Itoa(n+2) + `,"more":false}`
	r := &Reader{c: &mapCaller{graph: raw}, Caps: Caps{Graph: true}}
	g, err := r.Graph(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Nodes) != maxGraph || !g.More || g.Total != n {
		t.Fatalf("nodes %d more %v total %d", len(g.Nodes), g.More, g.Total)
	}
	zeros := 0
	for _, x := range g.Nodes {
		if strings.HasPrefix(x.Path, "views/") {
			t.Fatalf("a saved view is on the Map: %s", x.Path)
		}
		if x.Degree == 0 {
			zeros++
		}
	}
	// degrees 0..49, 102 pages of each: the 100 left out are of degree 0, so two of them stay
	if zeros != 2 {
		t.Errorf("%d pages of degree 0 stayed: the least linked go first", zeros)
	}
	for _, l := range g.Links {
		if l[0] < 0 || l[1] < 0 || l[0] >= len(g.Nodes) || l[1] >= len(g.Nodes) {
			t.Fatalf("a link out of range: %v", l)
		}
	}
	// a view only: nothing on the Map
	r.c = &mapCaller{graph: `{"nodes":[["views/today.md","Today","2026-01-01",0]],"links":[],"total":1}`}
	if g, err := r.Graph(context.Background(), ""); err != nil || len(g.Nodes) != 0 || g.Total != 0 {
		t.Errorf("a memory of views only: %+v %v", g, err)
	}
}

// with nothing in the log the cursor is now, not 0: with 0 the next answer would again be «the first one» and the first
// event after it would never pulse
func TestMapEventsCursorWithAnEmptyLogIsNow(t *testing.T) {
	m := &mapCaller{graph: mapSample}
	p := mapServer(t, m)
	var out struct {
		Status string
		Cursor int64
	}
	json.Unmarshal(p.get("/map/events").Body.Bytes(), &out)
	if out.Status != "ready" || out.Cursor <= 0 || time.Now().Unix()-out.Cursor > 5 {
		t.Errorf("an empty log: %+v", out)
	}
}

// the page's own readings (the log, the graph, the recent list) are not what the activity screen is about
func TestActivityLeavesOutThePagesOwnReadings(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339)
	m := &mapCaller{activity: []Activity{
		{At: now, By: "oauth:Kedalio page", Tool: "memory_list", Op: "activity"},
		{At: now, By: "oauth:Kedalio page", Tool: "memory_list", Op: "graph"},
		{At: now, By: "oauth:Kedalio page", Tool: "memory_list"},
		{At: now, By: "oauth:Claude Code", Tool: "memory_recall", Op: "search"},
		{At: now, By: "oauth:Claude Code", Tool: "memory_read", Paths: []string{"garden.md"}},
	}}
	r := &Reader{c: m, Caps: Caps{Activity: true}}
	rows, err := r.Activity(context.Background(), 50)
	if err != nil || len(rows) != 2 || rows[0].Tool != "memory_recall" || rows[1].Tool != "memory_read" {
		t.Errorf("%+v %v", rows, err)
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
	for _, path := range []string{"/map", "/map/data", "/map/events", "/map/events?since=7"} {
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
	if n < 3 {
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
