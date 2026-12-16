// Package chatimport reads what ChatGPT and Claude give a person who asks for their data and turns it into lines for
// Kedalio's inbox, where the owner picks what to keep. It never writes: the command that uses it hands the lines to
// memory_write, so a line passes the rules of any other write.
//
// Neither vendor publishes the schema of its export. What is read here is what the exports are seen to hold (the
// formats are described in docs/import-chat.md, with the sources), so every reader is lenient: a field that is not
// there is empty, a shape that is not known is counted and left out, never guessed.
package chatimport

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Kind is what an item is.
type Kind string

const (
	Memory  Kind = "memory"  // a saved memory, one fact or preference
	Chat    Kind = "chat"    // a conversation, as its title and how it began
	Project Kind = "project" // a Claude project: its name and what it says about itself
)

// Item is one thing to offer the owner.
type Item struct {
	// Key identifies the thing across runs (source, kind and the vendor's id, or a hash of the text): the same key is
	// never offered twice.
	Key    string
	Source string // ChatGPT, Claude or Text
	Kind   Kind
	Text   string // one line, without the label and the tag
	When   time.Time
	// project is the Claude project a memory belongs to, resolved to a name once every file is read
	project string
}

// Options say what to take.
type Options struct {
	// Chats is how many conversations, the newest first; negative takes all of them.
	Chats int
	// Source names the origin of a plain text or CSV file, which does not say it: "chatgpt", "claude" or empty.
	Source string
}

// Result is what Load found.
type Result struct {
	Items []Item
	// Notes tell what was left out and why (a file of account data, a shape that was not recognised), once each.
	Notes []string
	// ChatsFound is how many conversations the files held, whatever Options.Chats kept.
	ChatsFound int
}

// Limits against a file that is not what it says: nothing is extracted to disk, but a stream is not read without end.
const (
	maxFileBytes  = 4 << 30
	maxElement    = 128 << 20 // one conversation, one memory file: read whole, so its size is the memory it costs ×4
	maxFiles      = 20000
	maxTextBytes  = 64 << 20
	maxLineRunes  = 900
	maxOpener     = 300
	maxEntryRunes = 900 // an inbox line is 1000 characters at most, and the line that says it waits for the owner is added
)

type file struct {
	name string
	open func() (io.ReadCloser, error)
}

// Load reads every path (a zip, a folder, a JSON file, a text or CSV file of memories) and returns the items. A path
// that cannot be read is an error; a file inside that is not one of ours is a note.
func Load(paths []string, o Options) (*Result, error) {
	var files []file
	var closers []io.Closer
	defer func() {
		for _, c := range closers {
			c.Close()
		}
	}()
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		switch {
		case st.IsDir():
			n := 0
			err := filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() || !d.Type().IsRegular() { // a link is a pointer to somewhere else: never followed
					return nil
				}
				if n++; n > maxFiles {
					return fmt.Errorf("%s holds more than %d files", p, maxFiles)
				}
				path = filepath.Clean(path)
				files = append(files, file{name: path, open: func() (io.ReadCloser, error) { return os.Open(path) }})
				return nil
			})
			if err != nil {
				return nil, err
			}
		case strings.EqualFold(filepath.Ext(p), ".zip"):
			zr, err := zip.OpenReader(p)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", p, err)
			}
			closers = append(closers, zr)
			if len(zr.File) > maxFiles {
				return nil, fmt.Errorf("%s holds more than %d files", p, maxFiles)
			}
			for _, f := range zr.File {
				if f.FileInfo().IsDir() || !f.Mode().IsRegular() {
					continue
				}
				f := f
				if f.UncompressedSize64 > maxFileBytes {
					continue // declared too big to be a file of ours; the note is made when the loader meets its kind
				}
				files = append(files, file{name: p + "!" + f.Name, open: func() (io.ReadCloser, error) { return f.Open() }})
			}
		default:
			path := p
			files = append(files, file{name: path, open: func() (io.ReadCloser, error) { return os.Open(path) }})
		}
	}
	ld := &loader{o: o, notes: map[string]bool{}, projects: map[string]string{}, seen: map[string]bool{}}
	// the same files in the same order whatever the folder walk gave
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	for _, f := range files {
		if err := ld.file(f); err != nil {
			return nil, err
		}
	}
	return ld.finish(), nil
}

type loader struct {
	o        Options
	items    []Item
	chats    []Item
	notes    map[string]bool
	order    []string
	projects map[string]string // uuid -> name
	seen     map[string]bool
}

func (l *loader) note(s string) {
	if !l.notes[s] {
		l.notes[s] = true
		l.order = append(l.order, s)
	}
}

// accountData are the files of an export that are about the person's account, not their memory: never read.
var accountData = map[string]string{
	"users.json": "account data", "user.json": "account data", "user_settings.json": "account settings",
	"message_feedback.json": "feedback on answers", "export_manifest.json": "the export's own list of files",
	"shared_conversations.json": "links to shared conversations", "model_comparisons.json": "model comparisons",
}

func (l *loader) file(f file) error {
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(f.name[strings.LastIndex(f.name, "!")+1:], "\\", "/")))
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	if why, ok := accountData[base]; ok {
		l.note(fmt.Sprintf("%s left out: %s", base, why))
		return nil
	}
	ext := filepath.Ext(base)
	switch ext {
	case ".json":
		return l.jsonFile(f, base)
	case ".txt", ".md", ".markdown", ".csv", ".text":
		return l.textFile(f, base, ext)
	}
	// attachments, images, chat.html and the rest: not text a memory is made of
	l.note(fmt.Sprintf("%s files left out (attachments, pages and other formats)", orNone(ext)))
	return nil
}

func orNone(ext string) string {
	if ext == "" {
		return "files without an extension"
	}
	return ext
}

func (l *loader) add(it Item) {
	if l.seen[it.Key] {
		return
	}
	l.seen[it.Key] = true
	if it.Kind == Chat {
		l.chats = append(l.chats, it)
		return
	}
	l.items = append(l.items, it)
}

func (l *loader) finish() *Result {
	res := &Result{ChatsFound: len(l.chats)}
	chats := l.chats
	sort.SliceStable(chats, func(i, j int) bool { return chats[i].When.After(chats[j].When) })
	if l.o.Chats >= 0 && len(chats) > l.o.Chats {
		chats = chats[:l.o.Chats]
	}
	for _, it := range l.items {
		if it.project != "" {
			name := l.projects[it.project]
			if name == "" {
				name = "a project"
			} else {
				name = "project «" + name + "»"
			}
			it.Text = name + ": " + it.Text
		}
		res.Items = append(res.Items, it)
	}
	res.Items = append(res.Items, chats...)
	res.Notes = l.order
	return res
}

// jsonFile reads an array (or one object) of what a vendor's JSON holds, element by element: a conversations file is
// over a hundred megabytes, and only one conversation is in memory at a time.
func (l *loader) jsonFile(f file, base string) error {
	r, err := f.open()
	if err != nil {
		return err
	}
	defer r.Close()
	lr := &elementReader{r: io.LimitReader(r, maxFileBytes)}
	br := bufio.NewReaderSize(lr, 1<<20)
	dec := json.NewDecoder(br)
	lr.dec, lr.br = dec, br
	unknown := 0
	one := func(raw json.RawMessage) {
		if !l.element(raw) {
			unknown++
		}
	}
	first := firstByte(br)
	switch first {
	case '[':
		if _, err := dec.Token(); err != nil {
			l.note(fmt.Sprintf("%s left out: not JSON", base))
			return nil
		}
		for dec.More() {
			var raw json.RawMessage
			lr.mark()
			if err := dec.Decode(&raw); err != nil {
				if errors.Is(err, errElementTooBig) {
					l.note(fmt.Sprintf("%s: an entry over %d MB stopped the reading there; what came before is used", base, maxElement>>20))
				} else {
					l.note(fmt.Sprintf("%s is cut short or damaged: what was read before the damage is used", base))
				}
				break
			}
			one(raw)
		}
	case '{':
		var raw json.RawMessage
		lr.mark()
		if err := dec.Decode(&raw); err != nil {
			l.note(fmt.Sprintf("%s left out: not JSON, or an object over %d MB", base, maxElement>>20))
			return nil
		}
		one(raw)
	default:
		l.note(fmt.Sprintf("%s left out: not JSON", base))
		return nil
	}
	if unknown > 0 {
		l.note(fmt.Sprintf("%s: %d entries of a shape that is not known were left out", base, unknown))
	}
	return nil
}

// element tells the vendor's shape of one JSON object by what it holds, whatever its file is called.
func (l *loader) element(raw json.RawMessage) bool {
	var probe map[string]json.RawMessage
	if json.Unmarshal(raw, &probe) != nil {
		return false
	}
	has := func(k string) bool { _, ok := probe[k]; return ok }
	switch {
	case has("mapping"):
		l.chatGPTChat(raw)
	case has("chat_messages"):
		l.claudeChat(raw)
	case has("conversations_memory") || has("project_memories"):
		l.claudeMemory(raw)
	case has("name") && (has("prompt_template") || has("docs") || (has("uuid") && has("description"))) && !has("email_address"):
		l.claudeProject(raw)
	default:
		return false
	}
	return true
}

// ---- ChatGPT

type gptChat struct {
	ID             string              `json:"id"`
	ConversationID string              `json:"conversation_id"`
	Title          string              `json:"title"`
	CreateTime     *float64            `json:"create_time"`
	UpdateTime     *float64            `json:"update_time"`
	CurrentNode    string              `json:"current_node"`
	Mapping        map[string]*gptNode `json:"mapping"`
}

type gptNode struct {
	Parent   *string  `json:"parent"`
	Children []string `json:"children"`
	Message  *gptMsg  `json:"message"`
}

type gptMsg struct {
	Author struct {
		Role string `json:"role"`
	} `json:"author"`
	Content struct {
		Type  string            `json:"content_type"`
		Parts []json.RawMessage `json:"parts"`
	} `json:"content"`
	CreateTime *float64 `json:"create_time"`
	Metadata   struct {
		Hidden bool `json:"is_visually_hidden_from_conversation"`
	} `json:"metadata"`
}

func (m *gptMsg) text() string {
	if m == nil || m.Metadata.Hidden {
		return ""
	}
	// custom instructions, tool output and the like are content types of their own, not what was said
	if t := m.Content.Type; t != "text" && t != "multimodal_text" {
		return ""
	}
	var b strings.Builder
	for _, p := range m.Content.Parts {
		var s string
		if json.Unmarshal(p, &s) == nil && strings.TrimSpace(s) != "" {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(s)
		}
	}
	return b.String()
}

func (l *loader) chatGPTChat(raw json.RawMessage) {
	var c gptChat
	if json.Unmarshal(raw, &c) != nil || len(c.Mapping) == 0 {
		return
	}
	id := firstNonEmpty(c.ConversationID, c.ID)
	// the active branch: from the current node up to the root. Without it, from the newest leaf.
	cur := c.CurrentNode
	if _, ok := c.Mapping[cur]; !ok {
		cur = newestLeaf(c.Mapping)
	}
	var path []*gptMsg
	for seen := map[string]bool{}; cur != "" && !seen[cur]; {
		seen[cur] = true
		n := c.Mapping[cur]
		if n == nil {
			break
		}
		path = append(path, n.Message)
		if n.Parent == nil {
			break
		}
		cur = *n.Parent
	}
	var opener string
	count := 0
	for i := len(path) - 1; i >= 0; i-- {
		m := path[i]
		if m == nil || (m.Author.Role != "user" && m.Author.Role != "assistant") {
			continue
		}
		t := m.text()
		if t == "" {
			continue
		}
		count++
		if opener == "" && m.Author.Role == "user" {
			opener = t
		}
	}
	if opener == "" {
		return
	}
	when := unix(c.UpdateTime)
	if when.IsZero() {
		when = unix(c.CreateTime)
	}
	if id == "" {
		id = hash(c.Title + "|" + opener)
	}
	l.add(chatItem("ChatGPT", id, c.Title, opener, count, firstTime(unix(c.CreateTime), when), when))
}

func newestLeaf(m map[string]*gptNode) string {
	best, bt := "", -1.0
	for id, n := range m {
		if n == nil || len(n.Children) > 0 {
			continue
		}
		t := 0.0
		if n.Message != nil && n.Message.CreateTime != nil {
			t = *n.Message.CreateTime
		}
		if t > bt || (t == bt && id < best) {
			best, bt = id, t
		}
	}
	return best
}

// ---- Claude

type claudeChat struct {
	UUID     string `json:"uuid"`
	Name     string `json:"name"`
	Created  string `json:"created_at"`
	Updated  string `json:"updated_at"`
	Messages []struct {
		Sender  string `json:"sender"`
		Text    string `json:"text"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"chat_messages"`
}

func (l *loader) claudeChat(raw json.RawMessage) {
	var c claudeChat
	if json.Unmarshal(raw, &c) != nil {
		return
	}
	var opener string
	count := 0
	for _, m := range c.Messages {
		t := m.Text
		if t == "" {
			var b []string
			for _, p := range m.Content {
				if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
					b = append(b, p.Text)
				}
			}
			t = strings.Join(b, " ")
		}
		if strings.TrimSpace(t) == "" {
			continue
		}
		count++
		if opener == "" && m.Sender == "human" {
			opener = t
		}
	}
	if opener == "" {
		return
	}
	id := firstNonEmpty(c.UUID, hash(c.Name+"|"+opener))
	created, updated := isoTime(c.Created), isoTime(c.Updated)
	l.add(chatItem("Claude", id, c.Name, opener, count, firstTime(created, updated), firstTime(updated, created)))
}

func (l *loader) claudeMemory(raw json.RawMessage) {
	var m struct {
		Conversations string            `json:"conversations_memory"`
		Projects      map[string]string `json:"project_memories"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return
	}
	for _, c := range memoryLines(m.Conversations) {
		l.add(memoryItem("Claude", c, ""))
	}
	ids := make([]string, 0, len(m.Projects))
	for id := range m.Projects {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		for _, c := range memoryLines(m.Projects[id]) {
			l.add(memoryItem("Claude", c, id))
		}
	}
}

func (l *loader) claudeProject(raw json.RawMessage) {
	var p struct {
		UUID, Name, Description string
		PromptTemplate          string `json:"prompt_template"`
	}
	var any map[string]json.RawMessage
	if json.Unmarshal(raw, &any) != nil {
		return
	}
	str := func(k string) string {
		var s string
		json.Unmarshal(any[k], &s)
		return s
	}
	p.UUID, p.Name, p.Description, p.PromptTemplate = str("uuid"), str("name"), str("description"), str("prompt_template")
	if strings.TrimSpace(p.Name) == "" {
		return
	}
	l.projects[p.UUID] = clean(p.Name)
	text := "«" + clean(p.Name) + "»"
	if d := clean(p.Description); d != "" {
		text += ": " + cut(d, maxOpener)
	}
	if t := clean(p.PromptTemplate); t != "" {
		text += " (its instructions begin: " + cut(t, maxOpener) + ")"
	}
	id := firstNonEmpty(p.UUID, hash(p.Name))
	l.add(Item{Key: "claude:project:" + id, Source: "Claude", Kind: Project, Text: text})
}

// ---- text and CSV

func (l *loader) textFile(f file, base, ext string) error {
	r, err := f.open()
	if err != nil {
		return err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, maxTextBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxTextBytes {
		l.note(fmt.Sprintf("%s left out: over %d MB of text is not a list of memories", base, maxTextBytes>>20))
		return nil
	}
	if !utf8.Valid(data) {
		l.note(fmt.Sprintf("%s left out: not UTF-8 text", base))
		return nil
	}
	src := sourceOf(l.o.Source, f.name)
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var lines []memLine
	if ext == ".csv" {
		lines, err = csvLines(data)
		if err != nil {
			l.note(fmt.Sprintf("%s left out: %v", base, err))
			return nil
		}
	} else {
		lines = memoryLines(string(data))
	}
	for _, c := range lines {
		l.add(memoryItem(src, c, ""))
	}
	return nil
}

func sourceOf(given, name string) string {
	s := strings.ToLower(given + " " + filepath.Base(name))
	switch {
	case strings.Contains(s, "chatgpt") || strings.Contains(s, "openai") || strings.Contains(s, "gpt"):
		return "ChatGPT"
	case strings.Contains(s, "claude") || strings.Contains(s, "anthropic"):
		return "Claude"
	}
	return "Text"
}

type memLine struct {
	text string
	when time.Time
}

var (
	bullet   = regexp.MustCompile(`^\s*(?:[-*•–·]|\d{1,3}[.)])\s+`)
	datedAt  = regexp.MustCompile(`^\s*[\[(]?(\d{4}-\d{2}-\d{2})(?:[T ][\d:.]+Z?)?[\])]?\s*[-–:]?\s*`)
	boldOnly = regexp.MustCompile(`^\s*(?:\*\*|__)[^*_]{1,80}(?:\*\*|__):?\s*$`)
)

// memoryLines splits a text of memories (a list copied from ChatGPT's settings, what Claude writes when asked for its
// memory, a paragraph of a Claude memory file) into one memory per line. A date the line starts with is the memory's.
func memoryLines(text string) []memLine {
	var out []memLine
	inCode := false
	label := ""
	for _, ln := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(strings.TrimSpace(ln), "```") {
			inCode = !inCode
			continue
		}
		// a line that only names a secret is judged with the line after it: together they say a password, or the label was
		// a heading and goes
		if label != "" && strings.TrimSpace(ln) != "" {
			if joined := label + " " + strings.TrimSpace(ln); looksStated(joined) {
				ln = joined
			}
			label = ""
		} else if secretLabel.MatchString(ln) {
			label = strings.TrimSpace(ln)
			continue
		}
		t := strings.TrimSpace(ln)
		if inCode && t == "" {
			continue
		}
		if t == "" || strings.HasPrefix(t, "#") || boldOnly.MatchString(t) || strings.Trim(t, "-=*_ ") == "" {
			continue
		}
		var when time.Time
		for i := 0; i < 2; i++ { // a bullet, then a date, then maybe a bullet again
			t = bullet.ReplaceAllString(t, "")
			if m := datedAt.FindStringSubmatch(t); m != nil && when.IsZero() {
				when, _ = time.Parse("2006-01-02", m[1])
				t = datedAt.ReplaceAllString(t, "")
			}
		}
		t = clean(t)
		if utf8.RuneCountInString(t) < 3 {
			continue
		}
		for _, part := range splitLong(t) {
			out = append(out, memLine{part, when})
		}
	}
	return out
}

// splitLong cuts a paragraph that does not fit an inbox line at its sentences.
func splitLong(t string) []string {
	if utf8.RuneCountInString(t) <= maxLineRunes {
		return []string{t}
	}
	var out []string
	var cur strings.Builder
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			out = append(out, s)
		}
		cur.Reset()
	}
	for _, s := range sentences(t) {
		if cur.Len() > 0 && utf8.RuneCountInString(cur.String())+utf8.RuneCountInString(s)+1 > maxLineRunes {
			flush()
		}
		if utf8.RuneCountInString(s) > maxLineRunes {
			flush()
			out = append(out, cut(s, maxLineRunes))
			continue
		}
		if cur.Len() > 0 {
			cur.WriteByte(' ')
		}
		cur.WriteString(s)
	}
	flush()
	return out
}

func sentences(t string) []string {
	var out []string
	start := 0
	rs := []rune(t)
	for i, r := range rs {
		if (r == '.' || r == '!' || r == '?') && (i+1 == len(rs) || rs[i+1] == ' ') {
			out = append(out, strings.TrimSpace(string(rs[start:i+1])))
			start = i + 1
		}
	}
	if start < len(rs) {
		out = append(out, strings.TrimSpace(string(rs[start:])))
	}
	return out
}

var (
	textColumns = []string{"memory", "memories", "memory text", "text", "content", "note", "value", "entry"}
	dateColumns = []string{"date", "created", "created_at", "timestamp", "time", "created at"}
)

func csvLines(data []byte) ([]memLine, error) {
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("not a readable CSV (%v)", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	col, dcol, start := 0, -1, 0
	for i, h := range rows[0] {
		h = strings.ToLower(strings.TrimSpace(h))
		if contains(textColumns, h) && start == 0 {
			col, start = i, 1
		}
		if contains(dateColumns, h) {
			dcol = i
		}
	}
	if start == 0 {
		dcol = -1 // no header: the first column is the memory
	}
	var out []memLine
	for _, row := range rows[start:] {
		if col >= len(row) {
			continue
		}
		var when time.Time
		if dcol >= 0 && dcol < len(row) {
			when = firstTime(isoTime(row[dcol]), parseDay(row[dcol]))
		}
		for _, m := range memoryLines(row[col]) {
			if m.when.IsZero() {
				m.when = when
			}
			out = append(out, m)
		}
	}
	return out, nil
}

// ---- items

func memoryItem(source string, m memLine, project string) Item {
	key := strings.ToLower(source) + ":memory:" + hash(project+"|"+strings.ToLower(m.text))
	return Item{Key: key, Source: source, Kind: Memory, Text: m.text, When: m.when, project: project}
}

func chatItem(source, id, title, opener string, count int, created, when time.Time) Item {
	title, opener = clean(title), clean(opener)
	var b strings.Builder
	if title != "" {
		b.WriteString("«" + cut(title, 120) + "» ")
	}
	b.WriteString("(")
	if !created.IsZero() {
		b.WriteString(created.UTC().Format("2006-01-02") + ", ")
	}
	if count == 1 {
		b.WriteString("1 message): ")
	} else {
		fmt.Fprintf(&b, "%d messages): ", count)
	}
	b.WriteString(cut(opener, maxOpener))
	return Item{Key: strings.ToLower(source) + ":chat:" + id, Source: source, Kind: Chat, Text: b.String(), When: when}
}

// Tag is the short mark an inbox line carries, so that a second run finds the line it already wrote.
func (it Item) Tag() string {
	h := sha256.Sum256([]byte(it.Key))
	return hex.EncodeToString(h[:6])
}

// Entry is the inbox line: the text, then where it comes from and the mark that finds it again. It is one line of at most
// 900 characters (an inbox line takes 1000, and the line that says it waits for the owner is added). The whole line, mark
// included, is what goes on a page when the owner keeps it: the inbox gives a line up only when each of its sentences is on
// a page, so the line is written to be copied as it stands.
func (it Item) Entry() string {
	body := it.Text
	if !it.When.IsZero() && it.Kind == Memory {
		body = it.When.UTC().Format("2006-01-02") + " " + body
	}
	tail := " (" + it.Source + " " + string(it.Kind) + ", import:" + it.Tag() + ")"
	room := maxEntryRunes - utf8.RuneCountInString(tail)
	return cut(body, room) + tail
}

// Words is how many words the memory counts in the line (letters and digits in a row): the inbox is limited in them.
func Words(s string) int { return len(wordRe.FindAllString(s, -1)) }

var wordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

// ---- secrets

// Drop is an item left out, and what it looked like (kinds, never values).
type Drop struct {
	Item Item
	Why  string
}

// strongWord names a password or a key; weakWord a word that is one only when a value follows it («pin 4821»), as it is
// also a thing one pins or passes.
const (
	strongWord = `(?:password|passwd|passphrase|passcode|pwd|parola d'ordine|passwort|kennwort|contrase[ñn]a|clave|mot de passe|mdp|senha|api[ _-]?key|secret key|private key|chiave privata|recovery code|codice di recupero)`
	weakWord   = `(?:pin|pass)`
)

var (
	// the word, up to five words later «is», «è», a colon or an equals sign, and a value
	statedSecret = regexp.MustCompile(`(?i)\b` + strongWord + `\b(?:[\s\p{P}]+[\p{L}\p{N}']+){0,5}?(?:\s+(?:is|are|was|è|ist|es|est|é)\s+|\s*[:=]\s*)\S{4,}`)
	// the word directly followed by a value: for the weak words only one that has a digit or a symbol in it counts
	wordThenValue = regexp.MustCompile(`(?i)\b(` + strongWord + `|` + weakWord + `)\b(?:\s+(?:is|è)\s+|[\s:=]+)(\S+)`)
	// the weak words by themselves with a colon or equals sign and a value, or a value of digits: «pin: 4821», «il PIN della carta è 4821»
	weakStated = regexp.MustCompile(`(?i)\b` + weakWord + `\b(?:[\s\p{P}]+[\p{L}\p{N}']+){0,5}?(?:\s+(?:is|are|was|è|ist|es|est|é)\s+|\s*[:=]\s*)\S*[0-9]\S*`)
	// a line that only names a secret («Password:»): the value is on the next line, which goes with it
	secretLabel = regexp.MustCompile(`(?i)^\W*(?:` + strongWord + `|` + weakWord + `)\W*$`)
)

// looksStated is whether a text says a password or key in words.
func looksStated(s string) bool {
	if statedSecret.MatchString(s) || weakStated.MatchString(s) {
		return true
	}
	for _, m := range wordThenValue.FindAllStringSubmatch(s, -1) {
		v := strings.Trim(m[2], `"'.,;)(`)
		if len([]rune(v)) >= 4 && strings.ContainsAny(v, "0123456789!@#$%^&*") {
			return true
		}
	}
	return false
}

// Screen splits the items into those safe to offer and those that look like a secret. shapes names the kinds of
// secret a text holds by its shape (vault.ShapeKinds) and mask hides what the owner's vault holds: a text either would
// change is dropped whole, never cut, and said so. The values are not kept in the Drop.
func Screen(items []Item, shapes func(string) []string, mask func(string) string) (kept []Item, dropped []Drop) {
	for _, it := range items {
		var why []string
		if shapes != nil {
			why = append(why, shapes(it.Text)...)
		}
		if looksStated(it.Text) {
			why = append(why, "a password or key stated in words")
		}
		if len(why) == 0 && mask != nil && mask(it.Text) != it.Text {
			why = append(why, "a value the vault of this computer holds")
		}
		if len(why) > 0 {
			it.Text = "" // what was found is not carried further
			dropped = append(dropped, Drop{it, strings.Join(why, ", ")})
			continue
		}
		kept = append(kept, it)
	}
	return kept, dropped
}

// ---- small helpers

// clean is a text as one line of printable characters: a line break, an escape or a NUL becomes a space, so that nothing
// in a conversation can start a new inbox entry or write to the terminal that shows the preview.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func cut(s string, n int) string {
	if n < 1 {
		n = 1
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n-1])) + "…"
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:8])
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}

func firstTime(a, b time.Time) time.Time {
	if !a.IsZero() {
		return a
	}
	return b
}

func unix(f *float64) time.Time {
	if f == nil || *f <= 0 {
		return time.Time{}
	}
	return time.Unix(int64(*f), 0).UTC()
}

func isoTime(s string) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s)); err == nil {
		return t.UTC()
	}
	return time.Time{}
}

func parseDay(s string) time.Time {
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return t
		}
	}
	return time.Time{}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// firstByte is the first byte of the stream that is not a space or a byte order mark, left unread.
func firstByte(br *bufio.Reader) byte {
	for {
		b, err := br.Peek(1)
		if err != nil {
			return 0
		}
		if b[0] == ' ' || b[0] == '\n' || b[0] == '\t' || b[0] == '\r' {
			br.ReadByte()
			continue
		}
		if b[0] == 0xef { // UTF-8 byte order mark
			if bom, _ := br.Peek(3); string(bom) == "\xef\xbb\xbf" {
				br.Discard(3)
				continue
			}
		}
		return b[0]
	}
}

var errElementTooBig = errors.New("one entry is too big to read")

// elementReader fails a read once more than maxElement bytes have gone through since the last mark, the decoder's own
// read-ahead included (a buffer of a megabyte): the decoder holds one whole entry, and an entry with no end is how a
// small file costs all the memory there is.
type elementReader struct {
	r     io.Reader
	dec   *json.Decoder
	br    *bufio.Reader
	read  int64
	since int64 // the decoder's offset at the mark
}

func (e *elementReader) mark() { e.since = e.dec.InputOffset() }

func (e *elementReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	e.read += int64(n)
	if e.read-e.since > maxElement+(2<<20) {
		// no bytes with the error: a decoder that is handed the end of an entry together with an error takes the entry
		return 0, errElementTooBig
	}
	return n, err
}
