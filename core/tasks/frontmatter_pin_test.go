package tasks

import (
	"fmt"
	"strings"
	"testing"
)

var pinBodies = []struct{ name, body string }{
	{"ok", "---\na: b\n---\n# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"},
	{"none", "# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"},
	{"only", "---\na: b\n---"},
	{"onlyNL", "---\na: b\n---\n"},
	{"unclosed", "---\na: b\n# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"},
	{"crlf", "---\r\na: b\r\n---\r\n# T\r\n\r\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\r\n"},
	{"glued", "---\na: b\n---# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"},
	{"empty", "---\n---\n# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"},
	{"leading", "\n---\na: b\n---\n# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"},
	{"twice", "---\na: b\n---\n---\nc: d\n---\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"},
	{"dashes", "---\na: b\n----x\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"},
	{"titled", "---\ntitle: \"Hi\"\naka: [X, Y]\n---\n# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"},
}

func pinRender() string {
	var b strings.Builder
	for _, c := range pinBodies {
		fmt.Fprintf(&b, "%s|%q|%q|%q\n", c.name, frontOf(c.body), logLines(c.body), summaryOf(c.body))
	}
	return b.String()
}

const pinGolden = `ok|["---\na: b\n---\n# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n" "a: b" "# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"]|["2026-10-26 · did a thing"]|"## Summary\nsum text"
none|[]|["2026-10-26 · did a thing"]|"## Summary\nsum text"
only|["---\na: b\n---" "a: b" ""]|[]|""
onlyNL|["---\na: b\n---\n" "a: b" ""]|[]|""
unclosed|[]|["2026-10-26 · did a thing"]|"## Summary\nsum text"
crlf|["---\na: b\n---\n# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n" "a: b" "# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"]|["2026-10-26 · did a thing"]|"## Summary\nsum text"
glued|["---\na: b\n---# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n" "a: b" "# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"]|["2026-10-26 · did a thing"]|"## Summary\nsum text"
empty|[]|["2026-10-26 · did a thing"]|"## Summary\nsum text"
leading|[]|["2026-10-26 · did a thing"]|"## Summary\nsum text"
twice|["---\na: b\n---\n---\nc: d\n---\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n" "a: b" "---\nc: d\n---\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"]|["2026-10-26 · did a thing"]|"## Summary\nsum text"
dashes|["---\na: b\n----x\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n" "a: b" "-x\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"]|["2026-10-26 · did a thing"]|"## Summary\nsum text"
titled|["---\ntitle: \"Hi\"\naka: [X, Y]\n---\n# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n" "title: \"Hi\"\naka: [X, Y]" "# T\n\n## Summary\nsum text\n\n## Log\n- 2026-10-26 · did a thing\n"]|["2026-10-26 · did a thing"]|"## Summary\nsum text"
`

// TestFrontMatterPinned records what each reader of a page's front matter did before they shared one reader:
// the same bodies, every edge (CRLF, front matter only, unclosed, glued, doubled).
func TestFrontMatterPinned(t *testing.T) {
	if got := pinRender(); got != pinGolden {
		t.Errorf("front matter behaviour changed:\n got: %s\nwant: %s", got, pinGolden)
	}
}
