package ui

import (
	"net/url"
	"strings"
	"time"
	"unicode"
)

// The activity in words: «Claude Code ha letto App fatture», one sentence per line of the log, equal lines in a row
// grouped, a day as the title, the technical facts behind «Dettagli». The core's log has the time, the author, the tool,
// the operation, the pages and the outcome, never the content: so a search is «ha cercato», not what it searched for.

func init() {
	for k, v := range actWords {
		cat[k] = v
	}
}

// verb phrases in the past, English and Italian (the Italian is a participle: «ha» or «hai» is added).
var actWords = map[string][2]string{
	"v.search":      {"searched", "cercato"},
	"v.ask":         {"asked the memory", "chiesto alla memoria"},
	"v.read":        {"read", "letto"},
	"v.write":       {"wrote", "scritto"},
	"v.edit":        {"changed", "modificato"},
	"v.append":      {"added a line to the diary", "aggiunto una riga al diario"},
	"v.remember":    {"remembered something", "ricordato qualcosa"},
	"v.move":        {"moved", "spostato"},
	"v.restore":     {"restored", "ripristinato"},
	"v.delete":      {"deleted", "cancellato"},
	"v.memory":      {"changed the memory", "modificato la memoria"},
	"v.pages":       {"looked at the list of pages", "guardato l'elenco delle pagine"},
	"v.due":         {"looked at what to check again", "guardato cosa ricontrollare"},
	"v.unanswered":  {"looked at the questions without an answer", "guardato le domande senza risposta"},
	"v.activity":    {"looked at the activity", "guardato l'attività"},
	"v.graph":       {"looked at the map", "guardato la mappa"},
	"v.state":       {"looked at the state of the memory", "guardato lo stato della memoria"},
	"v.tasks":       {"looked at the tasks", "guardato i task"},
	"v.tasksave":    {"saved a task", "salvato un task"},
	"v.session":     {"started a session", "iniziato una sessione"},
	"v.project":     {"linked a folder to a project", "collegato una cartella a un progetto"},
	"v.settings":    {"looked at the settings", "guardato le impostazioni"},
	"v.setting":     {"changed a setting", "cambiato un'impostazione"},
	"v.sources":     {"worked on documents", "lavorato sui documenti"},
	"v.upkeep":      {"tidied the memory", "riordinato la memoria"},
	"v.approve":     {"approved a client", "approvato un client"},
	"v.used":        {"used %s", "usato %s"},
	"o.nothing":     {" and found nothing", " e non ha trovato niente"},
	"o.refused":     {", but was not allowed", ", ma non gli è stato permesso"},
	"o.failed":      {", but it went wrong", ", ma è andata male"},
	"o.refused.you": {", but it was not allowed", ", ma non è stato permesso"},
	"aux.you":       {"You", ""},
}

// part is a piece of a sentence: text, or a link to a page of the memory.
type part struct{ Text, Href string }

// actItem is one sentence of the activity: equal ones in a row are one with a count.
type actItem struct {
	Key     string
	Parts   []part
	When    string // «2 minuti fa»
	Times   int
	Outcome string // the log's word, for the styling of a refusal or a failure
	// Details are the technical facts, behind «Dettagli».
	Details []detail
}

type detail struct{ Label, Value string }

// actGroup is a day and its sentences, newest first.
type actGroup struct {
	Day   string
	Items []actItem
}

// whoIs is how an author of the log is named in a sentence: «you» for the owner, the client's own name for an OAuth
// client, and a plain word for the page itself and the nightly job.
func whoIs(l *loc, by string) (name string, you bool) {
	switch {
	case by == "owner" || by == "":
		return l.T("who.you"), true
	case by == "upkeep":
		return l.T("who.upkeep"), false
	case strings.HasPrefix(by, "oauth:Kedalio page"):
		return l.T("who.page"), false
	case strings.HasPrefix(by, "oauth:"):
		return strings.TrimPrefix(by, "oauth:"), false
	case strings.HasPrefix(by, "token:"):
		return strings.TrimPrefix(by, "token:"), false
	}
	return by, false
}

// prettyPath is a page's path as a name people say: «projects/invoice-app.md» → «Invoice app».
func prettyPath(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	p = strings.TrimSuffix(p, ".md")
	p = strings.NewReplacer("-", " ", "_", " ").Replace(p)
	r := []rune(p)
	if len(r) > 0 {
		r[0] = unicode.ToUpper(r[0])
	}
	return string(r)
}

// verb is the phrase for a line of the log and whether it has a page for its object.
func verb(a Activity) (key string, object bool) {
	switch a.Tool {
	case "memory_recall":
		if a.Op == "search" {
			return "v.search", false
		}
		return "v.ask", false
	case "memory_read":
		return "v.read", true
	case "memory_write":
		switch a.Op {
		case "write":
			return "v.write", true
		case "edit":
			return "v.edit", true
		case "append":
			return "v.append", false
		case "remember":
			return "v.remember", false
		case "move":
			return "v.move", true
		case "restore":
			return "v.restore", true
		}
		return "v.memory", false
	case "memory_delete":
		return "v.delete", true
	case "memory_list":
		switch a.Op {
		case "due":
			return "v.due", false
		case "unanswered":
			return "v.unanswered", false
		case "activity":
			return "v.activity", false
		case "graph":
			return "v.graph", false
		case "health", "stats", "collections", "documents":
			return "v.state", false
		}
		return "v.pages", false
	case "tasks_brief", "tasks_list", "tasks_get":
		return "v.tasks", false
	case "tasks_save":
		return "v.tasksave", false
	case "session_start":
		return "v.session", false
	case "projects_link":
		return "v.project", false
	case "settings_get":
		return "v.settings", false
	case "settings_set":
		return "v.setting", false
	case "memory_sources":
		return "v.sources", false
	case "memory_upkeep":
		return "v.upkeep", false
	case "clients_approve":
		return "v.approve", false
	}
	return "v.used", false
}

// sentence is a line of the log as people say it.
func sentence(l *loc, base string, a Activity, title func(string) string) []part {
	name, you := whoIs(l, a.By)
	key, object := verb(a)
	phrase := l.T(key)
	if key == "v.used" {
		phrase = l.T(key, a.Tool)
	}
	var head string
	switch {
	case l.code == "it" && you:
		head = "Hai " + phrase
	case l.code == "it":
		head = name + " ha " + phrase
	case you:
		head = l.T("aux.you") + " " + phrase
	default:
		head = name + " " + phrase
	}
	if r := []rune(head); len(r) > 0 {
		head = string(unicode.ToUpper(r[0])) + string(r[1:])
	}
	parts := []part{{Text: head}}
	if object && len(a.Paths) > 0 {
		parts[0].Text += " "
		for i, p := range a.Paths {
			if i > 0 {
				parts = append(parts, part{Text: ", "})
			}
			parts = append(parts, part{Text: title(p), Href: base + "/page?path=" + url.QueryEscape(p)})
		}
	}
	tail := ""
	switch a.Outcome {
	case "nothing":
		tail = l.T("o.nothing")
	case "refused":
		tail = l.T("o.refused")
		if you {
			tail = l.T("o.refused.you")
		}
	case "error", "failed":
		tail = l.T("o.failed")
	}
	if tail != "" {
		parts = append(parts, part{Text: tail})
	}
	parts = append(parts, part{Text: "."})
	return parts
}

func partsText(ps []part) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.Text)
		b.WriteString("\x00")
		b.WriteString(p.Href)
		b.WriteString("\x01")
	}
	return b.String()
}

// humanize turns the log, newest first, into days of sentences. Equal sentences in a row are one, counted.
func humanize(l *loc, base string, rows []Activity, titles map[string]string) []actGroup {
	title := func(p string) string {
		if t := titles[p]; t != "" {
			return t
		}
		return prettyPath(p)
	}
	var groups []actGroup
	for _, a := range rows {
		at, err := time.Parse(time.RFC3339, a.At)
		if err != nil {
			continue
		}
		day := l.DayHeading(at)
		if len(groups) == 0 || groups[len(groups)-1].Day != day {
			groups = append(groups, actGroup{Day: day})
		}
		g := &groups[len(groups)-1]
		ps := sentence(l, base, a, title)
		if n := len(g.Items); n > 0 && partsText(g.Items[n-1].Parts) == partsText(ps) {
			g.Items[n-1].Times++
			continue
		}
		it := actItem{Key: a.At + "|" + a.By + "|" + a.Tool + "|" + a.Op + "|" + strings.Join(a.Paths, ","), Parts: ps,
			When: l.Ago(at), Times: 1, Outcome: a.Outcome}
		who, _ := whoIs(l, a.By)
		it.Details = []detail{{l.T("act.at"), at.In(l.zone).Format("15:04:05")}, {"", who}, {l.T("act.tool"), strings.TrimSpace(a.Tool + " " + a.Op)}}
		if len(a.Paths) > 0 {
			it.Details = append(it.Details, detail{"", strings.Join(a.Paths, ", ")})
		}
		it.Details = append(it.Details, detail{"", l.T("act.ms", a.MS)})
		g.Items = append(g.Items, it)
	}
	return groups
}
