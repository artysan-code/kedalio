package memory

import (
	"reflect"
	"testing"
)

func TestMakeAkaResolver(t *testing.T) {
	r := MakeAkaResolver(
		[]string{"people/alice.md", "people/bob.md", "work/Élan.md", "a/one.md", "b/two.md", "c/three.md"},
		map[string][]string{
			"people/alice.md": {"Ali", "Bob"}, // "Bob" is another page's file name: the file name wins
			"work/Élan.md":    {"Zèta"},
			"a/one.md":        {"Shared"},
			"b/two.md":        {"shared"},
			"c/three.md":      {"Città"},
		})
	for in, want := range map[string]string{
		"Ali": "people/alice.md", "ali": "people/alice.md", "ALI": "people/alice.md",
		"Bob":  "people/bob.md",
		"zèta": "work/Élan.md", "ZÈTA": "work/Élan.md", "città": "c/three.md", "CITTÀ": "c/three.md",
		"Shared":     "", // two pages claim it
		"x/Ali":      "", // a target with a folder never goes by aka
		"people/Ali": "",
		"Ali.md":     "people/alice.md",
		"missing":    "",
	} {
		if got := r(in); got != want {
			t.Errorf("resolve(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLinksAndGraphThroughAnAka(t *testing.T) {
	s, _ := memStore(t)
	must(s.Write(ctx, "people/alice-smith.md", "---\naka: [Ali, Città]\n---\n# Alice\n", "test"))
	must(s.Write(ctx, "notes/a.md", "See [[ali]].", "test"))
	must(s.Write(ctx, "notes/b.md", "See [[CITTÀ]] and [[Ghost]].", "test"))
	l := must(s.Links(ctx, "people/alice-smith.md", nil))
	if want := []string{"notes/a.md", "notes/b.md"}; !reflect.DeepEqual(l.Back, want) {
		t.Errorf("back %v, want %v", l.Back, want)
	}
	if out := must(s.Links(ctx, "notes/a.md", nil)).Out; len(out) != 1 || out[0].Path != "people/alice-smith.md" {
		t.Errorf("out %+v", out)
	}
	_, orphans, broken, err := s.Graph(ctx, s.Areas)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range orphans {
		if o == "people/alice-smith.md" {
			t.Errorf("an aka link is a link: orphans %v", orphans)
		}
	}
	if len(broken) != 1 || broken[0].Link != "Ghost" {
		t.Errorf("broken %v", broken)
	}

	// a second page claiming the same aka breaks the links by it, and the audit shows them
	must(s.Write(ctx, "people/ali-jones.md", "---\naka: [Ali]\n---\n# Ali Jones\n", "test"))
	_, _, broken, err = s.Graph(ctx, s.Areas)
	if err != nil {
		t.Fatal(err)
	}
	if len(broken) != 2 {
		t.Errorf("ambiguous aka: broken %v", broken)
	}
}
