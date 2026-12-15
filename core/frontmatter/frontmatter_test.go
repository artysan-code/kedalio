package frontmatter

import (
	"reflect"
	"testing"
)

func TestSplit(t *testing.T) {
	for _, c := range []struct {
		name, body, inner, text string
		ok                      bool
	}{
		{"plain", "---\na: b\n---\n# T\n", "a: b", "# T\n", true},
		{"none", "# T\n", "", "# T\n", false},
		{"only, no newline", "---\na: b\n---", "a: b", "", true},
		{"only", "---\na: b\n---\n", "a: b", "", true},
		{"unclosed", "---\na: b\n# T\n", "", "---\na: b\n# T\n", false},
		{"crlf is not front matter", "---\r\na: b\r\n---\r\n# T\r\n", "", "---\r\na: b\r\n---\r\n# T\r\n", false},
		{"glued text", "---\na: b\n---# T\n", "a: b", "# T\n", true},
		{"empty block", "---\n---\n# T\n", "", "---\n---\n# T\n", false},
		{"leading blank line", "\n---\na: b\n---\n", "", "\n---\na: b\n---\n", false},
		{"closing dashes with a tail", "---\na: b\n----x\n", "a: b", "-x\n", true},
		{"second block stays text", "---\na: b\n---\n---\nc: d\n---\n", "a: b", "---\nc: d\n---\n", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			inner, text, ok := Split(c.body)
			if inner != c.inner || text != c.text || ok != c.ok {
				t.Errorf("Split = %q, %q, %v; want %q, %q, %v", inner, text, ok, c.inner, c.text, c.ok)
			}
			if Text(c.body) != c.text {
				t.Errorf("Text = %q; want %q", Text(c.body), c.text)
			}
			if got := c.body[:End(c.body)]; got+c.text != c.body {
				t.Errorf("End cuts %q; the rest should be %q", got, c.text)
			}
		})
	}
}

func TestFields(t *testing.T) {
	got := Fields("---\ntitle: \"Hi\"\nkind:  entity \nis: 'x'\nnot a line\n---\n# T\n")
	want := map[string]string{"title": "Hi", "kind": "entity", "is": "x"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Fields = %v; want %v", got, want)
	}
	if got := Fields("# T\n"); len(got) != 0 {
		t.Errorf("no front matter: %v", got)
	}
}

func TestAka(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"none":   {"# X\n", nil},
		"one":    {"---\naka: A\n---\n", []string{"A"}},
		"inline": {"---\naka: [A, B]\n---\n", []string{"A", "B"}},
		"quoted": {"---\naka: [\"A, B\", C]\n---\n", []string{"A, B", "C"}},
		"block":  {"---\naka:\n  - A\n  - 'B'\nkind: x\n  - C\n---\n", []string{"A", "B"}},
		"multi":  {"---\naka: [A,\n  B]\nkind: x\n---\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Aka(c.body); !reflect.DeepEqual(got, c.want) {
				t.Errorf("Aka = %q; want %q", got, c.want)
			}
		})
	}
}

func TestSet(t *testing.T) {
	for _, c := range []struct {
		name, body, want string
	}{
		{"added", "---\na: b\n---\n# T\n", "---\na: b\nk: v\n---\n# T\n"},
		{"replaced in place", "---\nk: old\na: b\n---\n# T\n", "---\nk: v\na: b\n---\n# T\n"},
		{"no front matter", "\n\n# T\n", "---\nk: v\n---\n# T\n"},
		{"only front matter", "---\na: b\n---", "---\na: b\nk: v\n---\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Set(c.body, KV{"k", "v"}); got != c.want {
				t.Errorf("Set = %q; want %q", got, c.want)
			}
		})
	}
}
