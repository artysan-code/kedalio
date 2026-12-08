package mirror

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kedalio/core/db"
	"kedalio/core/memory"
	"kedalio/core/projects"
)

func TestWithAliases(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"no front matter", "# A\n", "# A\n"},
		{"no aka", "---\ntitle: A\n---\n# A\n", "---\ntitle: A\n---\n# A\n"},
		{"inline", "---\naka: [Alfa, Beta]\n---\n# A\n", "---\naka: [Alfa, Beta]\naliases: [Alfa, Beta]\n---\n# A\n"},
		{"odd spacing and quotes", "---\ntitle: A\naka:   [ 'Alfa',\"Be, ta\" ]  \nkind: x\n---\n# A\n",
			"---\ntitle: A\naka:   [ 'Alfa',\"Be, ta\" ]  \naliases: [Alfa, \"Be, ta\"]\nkind: x\n---\n# A\n"},
		{"single name", "---\naka: Alfa\n---\n", "---\naka: Alfa\naliases: [Alfa]\n---\n"},
		{"block list goes after the block", "---\naka:\n  - Alfa\n  - \"Beta\"\nkind: x\n---\nbody\n",
			"---\naka:\n  - Alfa\n  - \"Beta\"\naliases: [Alfa, Beta]\nkind: x\n---\nbody\n"},
		{"aliases there already", "---\naka: [Alfa]\naliases: [Other]\n---\n", "---\naka: [Alfa]\naliases: [Other]\n---\n"},
		{"alias there already", "---\naka: [Alfa]\nalias: Other\n---\n", "---\naka: [Alfa]\nalias: Other\n---\n"},
		{"names YAML would read as other types", "---\naka: [\"true\", \"null\", \"2024\", Yes2]\n---\n",
			"---\naka: [\"true\", \"null\", \"2024\", Yes2]\naliases: [\"true\", \"null\", \"2024\", Yes2]\n---\n"},
		{"CRLF page left alone", "---\r\naka: [Alfa]\r\n---\r\n", "---\r\naka: [Alfa]\r\n---\r\n"},
		{"empty aka", "---\naka: []\n---\n", "---\naka: []\n---\n"},
		{"aka only in the body", "# A\n\naka: [x]\n", "# A\n\naka: [x]\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := withAliases(c.in)
			if got != c.want {
				t.Errorf("withAliases:\n got %q\nwant %q", got, c.want)
			}
			if back := withoutAliases(got); back != c.in {
				t.Errorf("withoutAliases(withAliases):\n got %q\nwant %q", back, c.in)
			}
		})
	}
}

func TestWithoutAliasesKeepsWhatIsNotOurs(t *testing.T) {
	for _, in := range []string{
		"---\naka: [Alfa]\naliases: [Other]\n---\n",
		"---\naka: [Alfa]\ntitle: x\naliases: [Alfa]\n---\n", // not right after aka: the owner's own
		"---\naliases: [Alfa]\n---\n",
		"# A\n",
	} {
		if got := withoutAliases(in); got != in {
			t.Errorf("withoutAliases(%q) = %q, want it unchanged", in, got)
		}
	}
}

func TestExportThenImportReturnsPagesUnchanged(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := memory.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := projects.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	s := memory.New(d, nil)
	pages := map[string]string{
		"notes/alpha.md": "---\naka: [Alfa, \"Be, ta\"]\n---\n# Alpha\n",
		"notes/block.md": "---\naka:\n  - Gamma\n---\n# Block\n",
		"notes/plain.md": "# Plain\n",
	}
	for p, b := range pages {
		if _, err := s.Write(ctx, p, b, "alice"); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(t.TempDir(), "out")
	if err := Export(ctx, d, dir, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	_, got, _, err := ReadFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	for p := range pages {
		var stored string
		if err := d.QueryRowContext(ctx, "select body from docs where path = ?", p).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if got[p] != stored {
			t.Errorf("%s read back as %q, stored %q", p, got[p], stored)
		}
		file, err := os.ReadFile(filepath.Join(dir, p))
		if err != nil {
			t.Fatal(err)
		}
		if (stored != string(file)) != strings.Contains(stored, "aka:") {
			t.Errorf("%s: the exported file is %q for the stored page %q", p, file, stored)
		}
	}
}
