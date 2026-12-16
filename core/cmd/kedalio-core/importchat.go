package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/chatimport"
	"kedalio/core/mcp"
	"kedalio/core/memory"
	"kedalio/core/memory/search"
	"kedalio/core/projects"
	"kedalio/core/tasks"
	"kedalio/core/vault"
	"kedalio/protocol"
)

// The inbox takes about this many words (core/mcp/rules.go, maxWordsLog): what is said in passing waits there to be sorted
// and does not pile up. A run adds what fits; the rest comes with the next run, after the inbox has been sorted. The
// numbers are estimates with a margin: the memory's own check has the last word, and a refusal for length ends the run.
const (
	inboxWords = 1000
	// a run fills the inbox to about half: what the assistants save in passing (remember, append) goes there too, and a full
	// inbox refuses it
	inboxFill         = 500
	entryOverhead     = 5 + 9 // the day and time the inbox puts before a line (five words), and the line that says it waits for the owner
	waitsForOwnerLine = "why: token: from import-chat, waits for the owner"
)

const importChatUsage = "usage: kedalio-core import-chat [-data dir] [-chats N|all] [-source chatgpt|claude] [-write] <export> [<export> ...]\n       kedalio-core import-chat [-data dir] -clear [-discard]"

// runImportChat is `kedalio-core import-chat`: what ChatGPT and Claude give a person who asks for their data (the zip
// of the export, the memories copied from their settings as a text or CSV file) goes into the inbox, where the owner
// picks what to keep. It never writes a page: every line is an `append` to the inbox through the memory_write tool, so
// it passes the rules of any other write (a secret is refused there as well as left out here). Without -write it only
// shows what would be added. A second run adds nothing that a first one added, even if the owner has since moved it out
// of the inbox. Unlike `import`, it may run while a core is running on the same data.
func runImportChat(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("import-chat", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("data", env("DATA", ""), "folder of the database; empty: where `kedalio-core stdio` keeps it")
	chats := fs.String("chats", "50", "how many conversations to bring, the newest first (a number, or all); memories are always all")
	source := fs.String("source", "", "where a plain text or CSV file comes from (chatgpt or claude), when its name does not say")
	write := fs.Bool("write", false, "add the lines to the inbox; without it nothing is written")
	clear := fs.Bool("clear", false, "take out of the inbox the lines this command brought that now stand on a page")
	discard := fs.Bool("discard", false, "with -clear: also the lines that are not on a page (the person chose not to keep them)")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w; %s", err, importChatUsage)
	}
	if *discard && !*clear {
		return fmt.Errorf("-discard goes with -clear; %s", importChatUsage)
	}
	if *clear && (fs.NArg() > 0 || *write || *chats != "50" || *source != "") {
		return errNoClearPaths
	}
	if fs.NArg() == 0 && !*clear {
		return errors.New(importChatUsage)
	}
	n := -1
	if *chats != "all" {
		v, err := strconv.Atoi(*chats)
		if err != nil || v < 0 {
			return fmt.Errorf("-chats is a number or all, got %q; %s", *chats, importChatUsage)
		}
		n = v
	}
	if *data == "" {
		home, _ := os.UserHomeDir()
		cfg, _ := os.UserConfigDir()
		dir, err := defaultDataDir(runtime.GOOS, home, cfg, os.Getenv("XDG_DATA_HOME"))
		if err != nil {
			return err
		}
		*data = dir
	}
	if *clear {
		w, err := openChatImport(ctx, *data, true)
		if err != nil {
			return err
		}
		defer w.close()
		return clearInbox(ctx, w, *discard, out)
	}
	res, err := chatimport.Load(fs.Args(), chatimport.Options{Chats: n, Source: *source})
	if err != nil {
		return err
	}

	// the database is needed to know what is there already, and to write; a preview goes on without it
	w, dberr := openChatImport(ctx, *data, *write)
	if dberr != nil && *write {
		return dberr
	}
	defer w.close()
	var shapes func(string) []string = vault.ShapeKinds
	var mask func(string) string
	if w != nil {
		mask = w.mask
	}
	kept, dropped := chatimport.Screen(res.Items, shapes, mask)

	var fresh, already []chatimport.Item
	for _, it := range kept {
		if w != nil && w.has(ctx, it) {
			already = append(already, it)
		} else {
			fresh = append(fresh, it)
		}
	}
	// what fits in the inbox now, in order; the rest waits for the next run
	room := inboxFill
	if w != nil {
		room -= w.inboxWords(ctx)
	}
	fits := 0
	for _, it := range fresh {
		cost := chatimport.Words(it.Entry()) + entryOverhead
		if cost > room {
			break
		}
		room -= cost
		fits++
	}
	report(out, res, dropped, fresh, fits, already, dberr)
	if !*write {
		if fits > 0 {
			fmt.Fprintf(out, "\nNothing was written. Run it again with -write to add the first %d lines to the inbox.\n", fits)
		}
		return nil
	}
	if len(fresh) == 0 {
		fmt.Fprintln(out, "\nNothing new to add.")
		return nil
	}
	added, refused := 0, 0
	reasons := map[string]int{}
	full := false
	for _, it := range fresh[:fits] {
		why, err := w.append(ctx, it)
		if err != nil {
			return fmt.Errorf("after %d lines: %w", added, err)
		}
		if why != "" {
			if strings.Contains(why, "words") { // the inbox is full: the lines left are for the next run
				full = true
				break
			}
			refused++
			reasons[why]++
			continue
		}
		added++
	}
	fmt.Fprintf(out, "\nAdded %d lines to the inbox. They wait there: nothing became a page.\n", added)
	if left := len(fresh) - added - refused; left > 0 && (full || fits < len(fresh)) {
		fmt.Fprintf(out, "%d lines did not fit: the inbox holds about %d words. Sort the inbox (what is worth keeping goes to pages, and the line leaves the inbox), then run this again: it adds the rest and never the same line twice.\n", left, inboxWords)
	}
	if refused > 0 {
		var rs []string
		for r, c := range reasons {
			rs = append(rs, fmt.Sprintf("%s (%d)", r, c))
		}
		sort.Strings(rs)
		fmt.Fprintf(out, "%d lines were refused by the memory's rules: %s\n", refused, strings.Join(rs, "; "))
		return fmt.Errorf("%d lines refused: the rest was added", refused)
	}
	return nil
}

func report(out io.Writer, res *chatimport.Result, dropped []chatimport.Drop, fresh []chatimport.Item, fits int, already []chatimport.Item, dberr error) {
	count := func(items []chatimport.Item) (m, c, p int) {
		for _, it := range items {
			switch it.Kind {
			case chatimport.Memory:
				m++
			case chatimport.Chat:
				c++
			case chatimport.Project:
				p++
			}
		}
		return
	}
	m, c, p := count(res.Items)
	fmt.Fprintf(out, "Found: %d memories, %d conversations (%d brought", m, res.ChatsFound, c)
	if res.ChatsFound > c {
		fmt.Fprintf(out, "; -chats all brings the other %d", res.ChatsFound-c)
	}
	fmt.Fprintf(out, "), %d projects.\n", p)
	for _, n := range res.Notes {
		fmt.Fprintf(out, "Note: %s.\n", n)
	}
	if len(dropped) > 0 {
		why := map[string]int{}
		for _, d := range dropped {
			why[d.Item.Source+" "+string(d.Item.Kind)+": "+d.Why]++
		}
		var lines []string
		for k, v := range why {
			lines = append(lines, fmt.Sprintf("  %s (%d)", k, v))
		}
		sort.Strings(lines)
		fmt.Fprintf(out, "Left out because they look like secrets, which Kedalio never keeps (%d; the values are not shown):\n%s\n", len(dropped), strings.Join(lines, "\n"))
	}
	if dberr != nil {
		fmt.Fprintf(out, "No database to compare with (%v): lines already brought are not recognised in this preview.\n", dberr)
	}
	if len(already) > 0 {
		fmt.Fprintf(out, "Already brought before: %d, they are not added again.\n", len(already))
	}
	fmt.Fprintf(out, "New for the inbox: %d.\n", len(fresh))
	if fits < len(fresh) {
		fmt.Fprintf(out, "The inbox is small on purpose (about %d words, and a run fills only half so that the assistants can still save things there): %d of them go in this run and %d wait for the next, after the inbox is sorted.\n", inboxWords, fits, len(fresh)-fits)
	}
	const show = 8
	for i, it := range fresh {
		if i == show {
			fmt.Fprintf(out, "  … and %d more\n", len(fresh)-show)
			break
		}
		e := it.Entry()
		if r := []rune(e); len(r) > 160 {
			e = string(r[:159]) + "…"
		}
		fmt.Fprintf(out, "  %s\n", e)
	}
}

// chatImporter is the open database and the memory server a line is appended through.
type chatImporter struct {
	d       interface{ Close() error }
	store   *memory.Store
	areas   memory.Areas
	mask    func(string) string
	cs      *sdk.ClientSession
	cancel  context.CancelFunc
	inbox   string
	metaHas func(ctx context.Context, k string) bool
	metaPut func(ctx context.Context, k string) error
}

func (w *chatImporter) close() {
	if w == nil {
		return
	}
	if w.cs != nil {
		w.cs.Close()
	}
	if w.cancel != nil {
		w.cancel()
	}
	w.d.Close()
}

func metaKey(it chatimport.Item) string { return "import-chat:" + it.Tag() }

// has reports whether a line for the item was added before: recorded when it was, or still in the inbox.
func (w *chatImporter) has(ctx context.Context, it chatimport.Item) bool {
	if w.metaHas(ctx, metaKey(it)) {
		return true
	}
	cur, err := w.store.Get(ctx, w.inbox)
	if err != nil || cur == nil {
		return false
	}
	// the mark closes a line: the same words in the middle of a text are not a line of ours
	for _, l := range strings.Split(cur.Body, "\n") {
		if strings.HasSuffix(strings.TrimSpace(l), "import:"+it.Tag()+")") {
			return true
		}
	}
	return false
}

// inboxWords is how many words the inbox holds now.
func (w *chatImporter) inboxWords(ctx context.Context) int {
	cur, err := w.store.Get(ctx, w.inbox)
	if err != nil || cur == nil {
		return 0
	}
	return chatimport.Words(cur.Body)
}

// append adds the item's line to the inbox as memory_write op append would for an assistant. A line the memory's rules
// refuse is not an error of the run: it comes back as the reason.
func (w *chatImporter) append(ctx context.Context, it chatimport.Item) (refusedBecause string, err error) {
	res, err := w.cs.CallTool(ctx, &sdk.CallToolParams{Name: protocol.ToolMemoryWrite,
		Arguments: map[string]any{"op": "append", "where": "inbox", "text": it.Entry() + "\n" + waitsForOwnerLine}})
	if err != nil {
		return "", err
	}
	var text string
	for _, c := range res.Content {
		if t, ok := c.(*sdk.TextContent); ok {
			text += t.Text
		}
	}
	var ans struct {
		Refused bool     `json:"refused"`
		Errors  []string `json:"errors"`
	}
	_ = json.Unmarshal([]byte(text), &ans)
	if ans.Refused {
		return strings.Join(ans.Errors, "; "), nil
	}
	if res.IsError {
		return "", fmt.Errorf("memory_write: %s", text)
	}
	return "", w.metaPut(ctx, metaKey(it))
}

// openChatImport opens the instance's database as the other offline commands do (it can be open next to a running core)
// and starts the memory server in this process, with a client on the other end of a pipe.
func openChatImport(ctx context.Context, data string, write bool) (*chatImporter, error) {
	d, err := openData(data)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*chatImporter, error) { d.Close(); return nil, err }
	meta := chatMeta{d}
	if !write {
		// a preview only reads: no migration (so no copy of the database before one), no server, nothing written
		w := &chatImporter{d: d, store: memory.New(d, nil), metaHas: meta.has}
		var language string
		if err := d.QueryRowContext(ctx, "select v from memory_meta where k = 'language'").Scan(&language); err != nil {
			return fail(errors.New("this database has not been started yet: connect an assistant once, then run this again"))
		}
		w.inbox = memory.LanguageNamed(language).Areas.Inbox + "/inbox.md"
		if v, err := vault.Open(ctx, d, data); err == nil {
			w.mask = v.Mask
		}
		return w, nil
	}
	for _, m := range []func(context.Context, *sql.DB) error{memory.Migrate, vault.Migrate, tasks.Migrate, projects.Migrate} {
		if err := m(ctx, d); err != nil {
			return fail(err)
		}
	}
	index, err := search.New(ctx, d)
	if err != nil {
		return fail(err)
	}
	store := memory.New(d, index)
	var language, zone string
	for k, dst := range map[string]*string{"language": &language, "zone": &zone} {
		_ = d.QueryRowContext(ctx, "select v from memory_meta where k = ?", k).Scan(dst)
	}
	loc, err := tasks.LoadZone(zone)
	if err != nil {
		return fail(err)
	}
	areas := memory.LanguageNamed(language).Areas
	store.Areas = areas
	book := tasks.NewBook(store, d, "owner", loc, "owner")
	v, err := vault.Open(ctx, d, data)
	if err != nil {
		return fail(err)
	}
	var tok [32]byte
	if _, err := rand.Read(tok[:]); err != nil {
		return fail(err)
	}
	srv, err := mcp.New(mcp.Config{Memory: store, Search: index, Tasks: book, Mask: v.Mask,
		Token: hex.EncodeToString(tok[:]), Language: language, Zone: loc, By: "import-chat"})
	if err != nil {
		return fail(err)
	}
	sctx, cancel := context.WithCancel(ctx)
	ct, st := sdk.NewInMemoryTransports()
	go srv.Run(sctx, st)
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "kedalio-import-chat", Version: version}, nil).Connect(ctx, ct, nil)
	if err != nil {
		cancel()
		return fail(err)
	}
	return &chatImporter{
		d: d, store: store, areas: areas, mask: v.Mask, cs: cs, cancel: cancel, inbox: areas.Inbox + "/inbox.md",
		metaHas: meta.has, metaPut: meta.put,
	}, nil
}

// chatMeta is the record of what was brought, in memory_meta, which every version of the core already has: a key
// «import-chat:<tag>» a version that does not know it never reads.
type chatMeta struct{ d *sql.DB }

func (m chatMeta) has(ctx context.Context, k string) bool {
	var x string
	return m.d.QueryRowContext(ctx, "select v from memory_meta where k = ?", k).Scan(&x) == nil
}

func (m chatMeta) put(ctx context.Context, k string) error {
	_, err := m.d.ExecContext(ctx, "insert or ignore into memory_meta (k, v) values (?, ?)", k, time.Now().UTC().Format(time.RFC3339))
	return err
}
