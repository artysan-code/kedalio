package memory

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
		fmt.Fprintf(&b, "%s|FM=%q|Aka=%q|Title=%q|Lede=%q|Open=%v|Fact=%q|Words=%d|Set=%q|Idx=%q\n", c.name, FrontMatter(c.body), Aka(c.body), TitleOf("p/x", c.body), LedeOf(c.body), HasOpening(c.body), FactLines(c.body), pageWords(c.body), SetFrontMatter(c.body, FMValue{"k", "v"}), indexedBody(c.body))
	}
	return b.String()
}

const pinGolden = `ok|FM=map["a":"b"]|Aka=[]|Title="T"|Lede="One two three four five six seven eight."|Open=true|Fact=["One two three four five six seven eight."]|Words=9|Set="---\na: b\nk: v\n---\n# T\n\nOne two three four five six seven eight.\n"|Idx="---\na: b\n---\n# T\n\nOne two three four five six seven eight.\n"
none|FM=map[]|Aka=[]|Title="T"|Lede="One two three four five six seven eight."|Open=true|Fact=["One two three four five six seven eight."]|Words=9|Set="---\nk: v\n---\n# T\n\nOne two three four five six seven eight.\n"|Idx="# T\n\nOne two three four five six seven eight.\n"
only|FM=map["a":"b"]|Aka=[]|Title="x"|Lede=""|Open=false|Fact=[]|Words=0|Set="---\na: b\nk: v\n---\n"|Idx="---\na: b\n---"
onlyNL|FM=map["a":"b"]|Aka=[]|Title="x"|Lede=""|Open=false|Fact=[]|Words=0|Set="---\na: b\nk: v\n---\n"|Idx="---\na: b\n---\n"
unclosed|FM=map[]|Aka=[]|Title="T"|Lede="---"|Open=false|Fact=["One two three four five six seven eight."]|Words=11|Set="---\nk: v\n---\n---\na: b\n# T\n\nOne two three four five six seven eight.\n"|Idx="---\na: b\n# T\n\nOne two three four five six seven eight.\n"
crlf|FM=map[]|Aka=[]|Title="T"|Lede="---"|Open=false|Fact=["One two three four five six seven eight."]|Words=11|Set="---\nk: v\n---\n---\r\na: b\r\n---\r\n# T\r\n\r\nOne two three four five six seven eight.\r\n"|Idx="---\r\na: b\r\n---\r\n# T\r\n\r\nOne two three four five six seven eight.\r\n"
glued|FM=map["a":"b"]|Aka=[]|Title="T"|Lede="One two three four five six seven eight."|Open=true|Fact=["One two three four five six seven eight."]|Words=9|Set="---\na: b\nk: v\n---\n# T\n\nOne two three four five six seven eight.\n"|Idx="---\na: b\n---# T\n\nOne two three four five six seven eight.\n"
empty|FM=map[]|Aka=[]|Title="T"|Lede="---"|Open=false|Fact=["One two three four five six seven eight."]|Words=9|Set="---\nk: v\n---\n---\n---\n# T\n\nOne two three four five six seven eight.\n"|Idx="---\n---\n# T\n\nOne two three four five six seven eight.\n"
leading|FM=map[]|Aka=[]|Title="T"|Lede="---"|Open=false|Fact=["One two three four five six seven eight."]|Words=11|Set="---\nk: v\n---\n---\na: b\n---\n# T\n\nOne two three four five six seven eight.\n"|Idx="\n---\na: b\n---\n# T\n\nOne two three four five six seven eight.\n"
twice|FM=map["a":"b"]|Aka=[]|Title="x"|Lede="---"|Open=false|Fact=["One two three four five six seven eight."]|Words=10|Set="---\na: b\nk: v\n---\n---\nc: d\n---\nOne two three four five six seven eight.\n"|Idx="---\na: b\n---\n---\nc: d\n---\nOne two three four five six seven eight.\n"
dashes|FM=map["a":"b"]|Aka=[]|Title="x"|Lede="-x"|Open=false|Fact=["One two three four five six seven eight."]|Words=9|Set="---\na: b\nk: v\n---\n-x\nOne two three four five six seven eight.\n"|Idx="---\na: b\n----x\nOne two three four five six seven eight.\n"
titled|FM=map["aka":"[X, Y]" "title":"Hi"]|Aka=["X" "Y"]|Title="Hi"|Lede="One two three four five six seven eight."|Open=true|Fact=["One two three four five six seven eight."]|Words=9|Set="---\ntitle: \"Hi\"\naka: [X, Y]\nk: v\n---\n# T\n\nOne two three four five six seven eight.\n"|Idx="---\ntitle: \"Hi\"\naka: [X, Y]\n---\naka: X, Y\n\n# T\n\nOne two three four five six seven eight.\n"
`

// TestFrontMatterPinned records what each reader of a page's front matter did before they shared one reader:
// the same bodies, every edge (CRLF, front matter only, unclosed, glued, doubled).
func TestFrontMatterPinned(t *testing.T) {
	if got := pinRender(); got != pinGolden {
		t.Errorf("front matter behaviour changed:\n got: %s\nwant: %s", got, pinGolden)
	}
}
