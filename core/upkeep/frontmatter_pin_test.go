package upkeep

import (
	"fmt"
	"strings"
	"testing"
)

var pinBodies = []struct{ name, body string }{
	{"ok", "---\na: front words one two three four five six\n---\n# T\n\nOne two three four five six seven eight.\n"},
	{"none", "# T\n\nOne two three four five six seven eight.\n"},
	{"only", "---\na: front words one two three four five six\n---"},
	{"onlyNL", "---\na: front words one two three four five six\n---\n"},
	{"unclosed", "---\na: front words one two three four five six\n# T\n\nOne two three four five six seven eight.\n"},
	{"crlf", "---\r\na: front words one two three four five six\r\n---\r\n# T\r\n\r\nOne two three four five six seven eight.\r\n"},
	{"glued", "---\na: front words one two three four five six\n---# T\n\nOne two three four five six seven eight.\n"},
	{"empty", "---\n---\n# T\n\nOne two three four five six seven eight.\n"},
	{"leading", "\n---\na: front words one two three four five six\n---\n# T\n\nOne two three four five six seven eight.\n"},
	{"twice", "---\na: front words one two three four five six\n---\n---\nc: d\n---\nOne two three four five six seven eight.\n"},
	{"dashes", "---\na: front words one two three four five six\n----x\nOne two three four five six seven eight.\n"},
	{"titled", "---\ntitle: \"Hi\"\naka: [X, Y]\n---\n# T\n\nOne two three four five six seven eight.\n"},
}

func pinRender() string {
	var b strings.Builder
	for _, c := range pinBodies {
		fmt.Fprintf(&b, "%s|%v|%v\n", c.name, units(c.body), func() any { l, t := relationLines(c.body); return fmt.Sprint(l, t) }())
	}
	return b.String()
}

const pinGolden = `ok|[{One two three four five six seven eight. one two three four five six seven eight.}]|[] []
none|[{One two three four five six seven eight. one two three four five six seven eight.}]|[] []
only|[]|[] []
onlyNL|[]|[] []
unclosed|[{a: front words one two three four five six a: front words one two three four five six} {One two three four five six seven eight. one two three four five six seven eight.}]|[] []
crlf|[{a: front words one two three four five six a: front words one two three four five six} {One two three four five six seven eight. one two three four five six seven eight.}]|[] []
glued|[{One two three four five six seven eight. one two three four five six seven eight.}]|[] []
empty|[{One two three four five six seven eight. one two three four five six seven eight.}]|[] []
leading|[{a: front words one two three four five six a: front words one two three four five six} {One two three four five six seven eight. one two three four five six seven eight.}]|[] []
twice|[{One two three four five six seven eight. one two three four five six seven eight.}]|[] []
dashes|[{One two three four five six seven eight. one two three four five six seven eight.}]|[] []
titled|[{One two three four five six seven eight. one two three four five six seven eight.}]|[] []
`

// TestFrontMatterPinned records what each reader of a page's front matter did before they shared one reader:
// the same bodies, every edge (CRLF, front matter only, unclosed, glued, doubled).
func TestFrontMatterPinned(t *testing.T) {
	if got := pinRender(); got != pinGolden {
		t.Errorf("front matter behaviour changed:\n got: %s\nwant: %s", got, pinGolden)
	}
}
