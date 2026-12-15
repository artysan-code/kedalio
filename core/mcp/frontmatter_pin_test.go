package mcp

import (
	"fmt"
	"strings"
	"testing"
)

var pinBodies = []struct{ name, body string }{
	{"ok", "---\na: b\n---\n# T\n\nOne two three four five six seven eight.\n"},
	{"none", "# T\n\nOne two three four five six seven eight.\n"},
	{"only", "---\na: b\n---"},
	{"onlyNL", "---\na: b\n---\n"},
	{"unclosed", "---\na: b\n# T\n\nOne two three four five six seven eight.\n"},
	{"crlf", "---\r\na: b\r\n---\r\n# T\r\n\r\nOne two three four five six seven eight.\r\n"},
	{"glued", "---\na: b\n---# T\n\nOne two three four five six seven eight.\n"},
	{"empty", "---\n---\n# T\n\nOne two three four five six seven eight.\n"},
	{"leading", "\n---\na: b\n---\n# T\n\nOne two three four five six seven eight.\n"},
	{"twice", "---\na: b\n---\n---\nc: d\n---\nOne two three four five six seven eight.\n"},
	{"dashes", "---\na: b\n----x\nOne two three four five six seven eight.\n"},
	{"titled", "---\ntitle: \"Hi\"\naka: [X, Y]\n---\n# T\n\nOne two three four five six seven eight.\n"},
}

func pinRender() string {
	var b strings.Builder
	for _, c := range pinBodies {
		fmt.Fprintf(&b, "%s|%q\n", c.name, withoutFront(c.body))
	}
	return b.String()
}

const pinGolden = `ok|"# T\n\nOne two three four five six seven eight.\n"
none|"# T\n\nOne two three four five six seven eight.\n"
only|""
onlyNL|""
unclosed|"---\na: b\n# T\n\nOne two three four five six seven eight.\n"
crlf|"---\r\na: b\r\n---\r\n# T\r\n\r\nOne two three four five six seven eight.\r\n"
glued|"# T\n\nOne two three four five six seven eight.\n"
empty|"---\n---\n# T\n\nOne two three four five six seven eight.\n"
leading|"\n---\na: b\n---\n# T\n\nOne two three four five six seven eight.\n"
twice|"---\nc: d\n---\nOne two three four five six seven eight.\n"
dashes|"-x\nOne two three four five six seven eight.\n"
titled|"# T\n\nOne two three four five six seven eight.\n"
`

// TestFrontMatterPinned records what each reader of a page's front matter did before they shared one reader:
// the same bodies, every edge (CRLF, front matter only, unclosed, glued, doubled).
func TestFrontMatterPinned(t *testing.T) {
	if got := pinRender(); got != pinGolden {
		t.Errorf("front matter behaviour changed:\n got: %s\nwant: %s", got, pinGolden)
	}
}
