package memory

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Kind is what a page is: a `kind` in its front matter, one of five. `task` is a task page's own.
type Kind string

const (
	KindEntity  Kind = "entity"
	KindConcept Kind = "concept"
	KindEpisode Kind = "episode"
	KindSource  Kind = "source"
	KindTask    Kind = "task"
)

// IsKind reports whether k is one of the five kinds.
func IsKind(k string) bool {
	switch Kind(k) {
	case KindEntity, KindConcept, KindEpisode, KindSource, KindTask:
		return true
	}
	return false
}

// Areas are the folders the diary and the inbox live in, and the hint for the kind of a page that does not say it.
// Their names depend on the account's language.
type Areas struct {
	Self, Projects, Clients, People, Notes, Diary, Inbox string
}

// AreasIT are the Italian names, as the brain began (its pages never move); AreasEN serve every other language.
var (
	AreasIT = Areas{"io", "progetti", "clienti", "persone", "note", "diario", "inbox"}
	AreasEN = Areas{"me", "projects", "clients", "people", "notes", "diary", "inbox"}
)

var (
	fmRe   = regexp.MustCompile(`^---\n((?s:.*?))\n---\n?`)
	fmLine = regexp.MustCompile(`^([A-Za-z_][\w-]*):\s*(.*?)\s*$`)
	quoted = regexp.MustCompile(`^["'](.*)["']$`)
)

// FrontMatter returns the front matter's `key: value` lines, values as written (quotes taken off).
func FrontMatter(body string) map[string]string {
	out := map[string]string{}
	m := fmRe.FindStringSubmatch(body)
	if m == nil {
		return out
	}
	for _, l := range strings.Split(m[1], "\n") {
		if kv := fmLine.FindStringSubmatch(l); kv != nil {
			out[kv[1]] = quoted.ReplaceAllString(kv[2], "$1")
		}
	}
	return out
}

// Aka returns the other names a page declares in its front matter `aka`: a list inline (`[a, b]`), a block list
// (`- a` lines) or one name. A page known as "Qualificatore" under an English title is found by it.
func Aka(body string) []string {
	m := fmRe.FindStringSubmatch(body)
	if m == nil {
		return nil
	}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(quoted.ReplaceAllString(strings.TrimSpace(s), "$1"))
		if s != "" && len(out) < maxAka && utf8.RuneCountInString(s) <= maxAkaLen {
			out = append(out, s)
		}
	}
	inBlock, inFlow := false, false
	for _, l := range strings.Split(m[1], "\n") {
		// a flow list over several lines is not read: its lines are skipped up to the closing bracket, never taken as names
		if inFlow {
			inFlow = !strings.Contains(l, "]")
			continue
		}
		if kv := fmLine.FindStringSubmatch(l); kv != nil {
			inBlock = false
			if kv[1] != "aka" {
				continue
			}
			v := kv[2]
			switch {
			case v == "":
				inBlock = true
			case strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]"):
				for _, n := range splitList(v[1 : len(v)-1]) {
					add(n)
				}
			case strings.HasPrefix(v, "["):
				inFlow = true
			default:
				add(v)
			}
		} else if t := strings.TrimSpace(l); inBlock && strings.HasPrefix(t, "-") {
			add(strings.TrimPrefix(t, "-"))
		}
	}
	return out
}

// maxAka and maxAkaLen bound what a page can declare: a name is a handle, not a paragraph, and the list is read on every
// recall.
const (
	maxAka    = 8
	maxAkaLen = 80
)

// splitList cuts a flow list at its commas, except inside quotes: `"A, B", C` is two names.
func splitList(s string) []string {
	var out []string
	var quote rune
	start := 0
	for i, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == ',':
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// indexedBody is body as the search index reads it: the aka as a line opening the text, since the front matter is not
// indexed and the title it keeps must stay the plain one (it is shown, and starts every breadcrumb).
func indexedBody(body string) string {
	aka := Aka(body)
	if len(aka) == 0 {
		return body
	}
	end := len(fmRe.FindString(body))
	return body[:end] + "aka: " + strings.Join(aka, ", ") + "\n\n" + body[end:]
}

// NamesOf is what a page is called, for matching: its title, then its aka. The title alone is what is shown.
func NamesOf(title string, aka []string) string {
	if len(aka) == 0 {
		return title
	}
	return title + " (" + strings.Join(aka, ", ") + ")"
}

// FMValue is one `key: value` to set in a front matter; a slice of them keeps the order keys are added in.
type FMValue struct{ Key, Value string }

// SetFrontMatter returns the body with the values set in its front matter (added, or replaced in place), the rest
// untouched.
func SetFrontMatter(body string, values ...FMValue) string {
	m := fmRe.FindString(body)
	var lines []string
	if m != "" {
		lines = strings.Split(fmRe.FindStringSubmatch(body)[1], "\n")
	}
	for _, v := range values {
		found := false
		for i, l := range lines {
			if strings.HasPrefix(l, v.Key+":") {
				lines[i] = v.Key + ": " + v.Value
				found = true
				break
			}
		}
		if !found {
			lines = append(lines, v.Key+": "+v.Value)
		}
	}
	rest := strings.TrimLeft(body, "\n")
	if m != "" {
		rest = body[len(m):]
	}
	return "---\n" + strings.Join(lines, "\n") + "\n---\n" + rest
}

// KindIs is a kind with the optional free word that says what an entity is (person, project, organization…).
type KindIs struct {
	Kind Kind
	Is   string
}

// InferKind returns the kind a page's place suggests, for a page that does not say it: the old areas in either
// language.
func InferKind(path string, a Areas) KindIs {
	area := strings.SplitN(path, "/", 2)[0]
	switch area {
	case a.People:
		return KindIs{KindEntity, "person"}
	case a.Clients:
		return KindIs{KindEntity, "organization"}
	case a.Projects:
		return KindIs{KindEntity, "project"}
	case a.Self:
		return KindIs{KindEntity, "owner"}
	case a.Diary, a.Inbox:
		return KindIs{Kind: KindEpisode}
	}
	return KindIs{Kind: KindConcept}
}

// WithKind returns a page's kind as written, else as it was (`was`, the current version's), else from its place; and
// its body with that kind in the front matter. An unknown word in `kind` is not refused: the kind comes from the rest.
func WithKind(path, body string, a Areas, was *KindIs) (k KindIs, newBody string) {
	fm := FrontMatter(body)
	// only a task page (tasks/, written by the task book) is of kind task; on any other page the word is no kind
	var said *KindIs
	if IsKind(fm["kind"]) && Kind(fm["kind"]) != KindTask {
		said = &KindIs{Kind(fm["kind"]), fm["is"]}
	}
	switch {
	case said != nil:
		k = *said
	case was != nil:
		k = *was
	default:
		k = InferKind(path, a)
	}
	values := []FMValue{{"kind", string(k.Kind)}}
	if k.Is != "" && fm["is"] == "" {
		values = append(values, FMValue{"is", k.Is})
	}
	if said != nil && (k.Is == "" || fm["is"] != "") {
		newBody = body
	} else {
		newBody = SetFrontMatter(body, values...)
	}
	if fm["is"] != "" {
		k.Is = fm["is"]
	}
	return k, newBody
}
