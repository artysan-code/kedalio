package mirror

import (
	"regexp"
	"strings"

	"kedalio/core/memory"
)

// Obsidian links and finds a page by the names in its `aliases:` front matter; the memory keeps them as `aka:`. The
// export writes an `aliases:` line next to `aka:` so the vault knows them, and the import takes that generated line
// away, so a page that goes out and comes back is the same bytes. `aka:` stays the one source of truth: nothing reads
// `aliases:` back.

var (
	keyLine   = regexp.MustCompile(`^([A-Za-z_][\w-]*):`)
	needQuote = regexp.MustCompile(`^[\s\-?&*!|>%@` + "`" + `]|[,\[\]{}:#"']|\s$`)
	// A plain name YAML reads as a bool, null or number would reach Obsidian as that type, not as text.
	notText = regexp.MustCompile(`(?i)^(true|false|yes|no|on|off|y|n|null|~|[-+.]?\d[\d._eE+-]*|[-+]?\.(inf|nan))$`)
)

// frontMatter finds the lines of the page's front matter: the first line is `---` and the next `---` closes it. It
// returns the lines of the whole page and the index of the closing line, or -1 when the page has no front matter.
func frontMatter(body string) ([]string, int) {
	lines := strings.Split(body, "\n")
	if lines[0] != "---" {
		return lines, -1
	}
	for i := 1; i < len(lines); i++ {
		if lines[i] == "---" {
			return lines, i
		}
	}
	return lines, -1
}

// akaEnd is the index just after the `aka` entry in lines[1:closing]: its line and the lines that continue it (a
// block list, a flow list over several lines), up to the next key. -1 when there is no `aka`.
func akaEnd(lines []string, closing int) int {
	for i := 1; i < closing; i++ {
		m := keyLine.FindStringSubmatch(lines[i])
		if m == nil || m[1] != "aka" {
			continue
		}
		end := i + 1
		for end < closing && keyLine.FindString(lines[end]) == "" {
			end++
		}
		for end-1 > i && strings.TrimSpace(lines[end-1]) == "" {
			end--
		}
		return end
	}
	return -1
}

// aliasesLine is the line the export writes for names: a flow list, a name quoted when YAML would read it otherwise.
func aliasesLine(names []string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = n
		if needQuote.MatchString(n) || notText.MatchString(n) {
			q[i] = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(n) + `"`
		}
	}
	return "aliases: [" + strings.Join(q, ", ") + "]"
}

// hasAliases says whether the front matter already names a page's aliases, in either spelling Obsidian reads.
func hasAliases(lines []string, closing int) bool {
	for _, l := range lines[1:closing] {
		if m := keyLine.FindStringSubmatch(l); m != nil && (m[1] == "aliases" || m[1] == "alias") {
			return true
		}
	}
	return false
}

// withAliases adds `aliases: [..]` with the names of `aka` right after the `aka` entry. A page with no names, or one
// that has `aliases` (or `alias`) already, is returned as it is.
func withAliases(body string) string {
	lines, closing := frontMatter(body)
	if closing < 0 || hasAliases(lines, closing) {
		return body
	}
	names := memory.Aka(body)
	end := akaEnd(lines, closing)
	if len(names) == 0 || end < 0 {
		return body
	}
	out := append(append(append([]string{}, lines[:end]...), aliasesLine(names)), lines[end:]...)
	return strings.Join(out, "\n")
}

// withoutAliases is the reverse: it removes the line withAliases would have written, only when it stands right after
// the `aka` entry and equals the `aka` names. Any other `aliases` is the owner's and stays.
func withoutAliases(body string) string {
	lines, closing := frontMatter(body)
	if closing < 0 {
		return body
	}
	names := memory.Aka(body)
	end := akaEnd(lines, closing)
	if len(names) == 0 || end < 0 || end >= closing || lines[end] != aliasesLine(names) {
		return body
	}
	return strings.Join(append(append([]string{}, lines[:end]...), lines[end+1:]...), "\n")
}
