package mcp

import (
	"strings"
	"testing"
)

// aliceBianchiRig is a rig for an account whose owner is Alice Bianchi.
func aliceBianchiRig(t *testing.T, language string) *rig {
	return newLangRig(t, language, func(c *Config) { c.Owner = "Alice Bianchi" })
}

func seedPage(t *testing.T, r *rig, path, body string) {
	t.Helper()
	if _, err := r.srv.cfg.Memory.Write(ctx, path, body, "owner"); err != nil {
		t.Fatal(err)
	}
}

func pageText(t *testing.T, r *rig, path string) string {
	t.Helper()
	d, err := r.srv.cfg.Memory.Get(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if d == nil {
		return ""
	}
	return d.Body
}

func rememberAbout(t *testing.T, r *rig, text, about string) map[string]any {
	t.Helper()
	return mustCall(t, r.session(t), "memory_write", map[string]any{"op": "remember", "text": text, "about": about})
}

// A fact about the owner goes to the owner's own page, whatever way the owner is named, never to a page by name in the
// root (made, deleted and made again before), and never to somebody else's page.
func TestRememberAboutTheOwnerGoesToTheOwnersPage(t *testing.T) {
	for _, c := range []struct{ lang, self, people string }{{"English", "me", "people"}, {"Italian", "io", "persone"}} {
		t.Run(c.lang, func(t *testing.T) {
			r := aliceBianchiRig(t, c.lang)
			seedPage(t, r, c.self+"/about-alice.md", "# Alice Bianchi\n\nWho I am.\n")
			seedPage(t, r, "alice.md", "# Alice\n\nAn old page by the owner's name.\n")
			seedPage(t, r, c.people+"/alice-rossi.md", "# Alice Rossi\n\nA friend.\n")
			for i, about := range []string{"Alice", "alice bianchi", "ÁLICE", "Alice Bianchi"} {
				out := rememberAbout(t, r, "Likes tea "+strings.Repeat("x", i), about)
				if out["remembered"] != c.self+"/about-alice.md" || out["how"] != "about" {
					t.Errorf("about %q = %v", about, out)
				}
			}
			if b := pageText(t, r, c.self+"/about-alice.md"); !strings.Contains(b, "Likes tea xxx") {
				t.Errorf("owner page: %s", b)
			}
			if b := pageText(t, r, "alice.md"); strings.Contains(b, "Likes tea") {
				t.Errorf("the page by name took a fact: %s", b)
			}
			out := rememberAbout(t, r, "Moved to Turin", "Alice Rossi")
			if out["remembered"] != c.people+"/alice-rossi.md" {
				t.Errorf("somebody else's page: %v", out)
			}
		})
	}
}

// A main page titled «Who I am» names nobody, and is still the owner's: it comes after a page with the owner's name and
// before the short profile, which is kept to its 250 words.
func TestRememberAboutTheOwnerFindsThePageThatSaysWhoTheyAre(t *testing.T) {
	for _, c := range []struct{ lang, page, title, profile, named string }{
		{"English", "me/who-i-am.md", "Who I am", "me/short-profile.md", "me/about-alice.md"},
		{"Italian", "io/chi-sono.md", "Chi sono", "io/profilo-breve.md", "io/about-alice.md"},
	} {
		t.Run(c.lang, func(t *testing.T) {
			r := aliceBianchiRig(t, c.lang)
			seedPage(t, r, c.profile, "# Profile\n\nHow she works.\n")
			seedPage(t, r, strings.TrimSuffix(c.page, ".md")+"-notes.md", "# "+c.title+": notes\n\nOther notes.\n")
			seedPage(t, r, c.page, "# "+c.title+"\n\nA developer.\n")
			if out := rememberAbout(t, r, "Likes tea", "Alice"); out["remembered"] != c.page {
				t.Errorf("remember = %v", out)
			}
			seedPage(t, r, c.named, "# Alice Bianchi\n\nAll of it.\n")
			if out := rememberAbout(t, r, "Likes coffee", "Alice"); out["remembered"] != c.named {
				t.Errorf("with a page by the owner's name = %v", out)
			}
		})
	}
}

// With no page of the owner's own, the first fact makes it, titled in the language of the installation, and the next
// one lands on it; a page by the owner's name made later wins over it. No page by the owner's name is made.
func TestRememberAboutTheOwnerWithNoOwnerPageMakesIt(t *testing.T) {
	for _, c := range []struct{ lang, page, title, named string }{
		{"English", "me/about-me.md", "About me", "me/about-alice.md"},
		{"Italian", "io/chi-sono.md", "Chi sono", "io/about-alice.md"},
		{"Spanish", "yo/sobre-mi.md", "Sobre mí", "yo/about-alice.md"},
		{"French", "moi/a-propos-de-moi.md", "À propos de moi", "moi/about-alice.md"},
		{"German", "ich/uber-mich.md", "Über mich", "ich/about-alice.md"},
		{"Portuguese", "eu/sobre-mim.md", "Sobre mim", "eu/about-alice.md"},
	} {
		t.Run(c.lang, func(t *testing.T) {
			r := aliceBianchiRig(t, c.lang)
			self := c.page[:strings.Index(c.page, "/")]
			if self != r.srv.areas.Self {
				t.Fatalf("self area = %s", r.srv.areas.Self)
			}
			out := rememberAbout(t, r, "Likes tea", "me")
			if out["how"] != "new" || out["remembered"] != c.page {
				t.Fatalf("first = %v", out)
			}
			if b := pageText(t, r, c.page); !strings.Contains(b, "# "+c.title+"\n\nLikes tea\n") {
				t.Errorf("page: %q", b)
			}
			out = rememberAbout(t, r, "Likes coffee", "Alice")
			if out["how"] != "about" || out["remembered"] != c.page {
				t.Errorf("second = %v", out)
			}
			for _, p := range []string{"alice.md", "alice-bianchi.md"} {
				if pageText(t, r, p) != "" {
					t.Errorf("%s was made", p)
				}
			}
			seedPage(t, r, c.named, "# Alice Bianchi\n\nAll of it.\n")
			if out = rememberAbout(t, r, "Likes bread", "me"); out["remembered"] != c.named {
				t.Errorf("with a page by the owner's name = %v", out)
			}
		})
	}
}

// The upkeep never makes the owner's page, not even on a memory that has none.
func TestRememberAboutTheOwnerByTheUpkeepMakesNoPage(t *testing.T) {
	r, _, _, up := cloudRig(t)
	out, failed := call(t, up, "memory_write", map[string]any{"op": "remember", "text": "Likes tea", "about": "me"})
	if msg := wordsOf(out); !failed || !strings.Contains(msg, "the owner's page") {
		t.Errorf("refusal = %s", msg)
	}
	if pageText(t, r, "me/about-me.md") != "" {
		t.Error("the upkeep made the owner's page")
	}
}

// A project with a card and no page gets its page at <area>/<slug>.md, titled readably; the card is never written.
func TestRememberAboutAProjectWritesItsPageNotTheCard(t *testing.T) {
	for _, c := range []struct{ lang, area string }{{"English", "projects"}, {"Italian", "progetti"}} {
		t.Run(c.lang, func(t *testing.T) {
			r := aliceBianchiRig(t, c.lang)
			card := "---\nkind: entity\nis: card\n---\n# personal/foo-app\n\nWhere we were.\n"
			seedPage(t, r, c.area+"/personal/foo-app/card.md", card)
			for i, about := range []string{"personal/foo-app", c.area + "/personal/foo-app", "Personal/Foo-App"} {
				out := rememberAbout(t, r, "Uses sqlite "+strings.Repeat("x", i), about)
				if out["remembered"] != c.area+"/personal/foo-app.md" {
					t.Fatalf("about %q = %v", about, out)
				}
				if i == 0 && out["how"] != "new" {
					t.Errorf("first = %v", out)
				}
			}
			b := pageText(t, r, c.area+"/personal/foo-app.md")
			if !strings.Contains(b, "\n# Foo app\n") || !strings.Contains(b, "Uses sqlite xx") {
				t.Errorf("project page: %q", b)
			}
			if got := pageText(t, r, c.area+"/personal/foo-app/card.md"); got != card {
				t.Errorf("the card changed: %q", got)
			}
			if pageText(t, r, "personal/foo-app.md") != "" {
				t.Errorf("a page was made outside the projects area")
			}
		})
	}
}

// A card's own title is the page's, unless it is just the slug; an existing project page takes the note.
func TestRememberAboutAProjectUsesTheCardTitleAndTheExistingPage(t *testing.T) {
	r := aliceBianchiRig(t, "English")
	seedPage(t, r, "projects/bar/card.md", "---\nkind: entity\nis: card\n---\n# The Bar Shop\n\nCard.\n")
	if out := rememberAbout(t, r, "Opens at nine", "bar"); out["remembered"] != "projects/bar.md" || out["how"] != "new" {
		t.Fatalf("first = %v", out)
	}
	if b := pageText(t, r, "projects/bar.md"); !strings.Contains(b, "\n# The Bar Shop\n") {
		t.Errorf("title: %q", b)
	}
	seedPage(t, r, "projects/baz/card.md", "---\nkind: entity\nis: card\n---\n# Baz\n\nCard.\n")
	seedPage(t, r, "projects/baz.md", "# Baz\n\nThe project's page.\n")
	if out := rememberAbout(t, r, "Ships in May", "projects/baz"); out["remembered"] != "projects/baz.md" || out["how"] == "new" {
		t.Fatalf("existing = %v", out)
	}
	if b := pageText(t, r, "projects/baz.md"); !strings.Contains(b, "The project's page.") || !strings.Contains(b, "Ships in May") {
		t.Errorf("page: %q", b)
	}
}

// Any other name keeps making its page.
func TestRememberAboutAnotherNameStillMakesItsPage(t *testing.T) {
	r := aliceBianchiRig(t, "English")
	if out := rememberAbout(t, r, "Lives in Turin", "Zed"); out["remembered"] != "zed.md" || out["how"] != "new" {
		t.Errorf("remember = %v", out)
	}
}

// A card still titled with an old path (the project was renamed) gives no title: the page is named after the project.
func TestRememberAboutAProjectIgnoresACardTitledWithAPath(t *testing.T) {
	r := aliceBianchiRig(t, "English")
	seedPage(t, r, "projects/work/new-name/card.md", "# work/old\n\nWhere we were.\n")
	rememberAbout(t, r, "Uses sqlite", "work/new-name")
	if b := pageText(t, r, "projects/work/new-name.md"); !strings.Contains(b, "\n# New name\n") {
		t.Errorf("title: %s", b)
	}
}

// The owner's name is an option most installations leave out: then the owner's own pages say it, by the first words of
// the page that says who they are or by the file name the first run gives (about-<name>).
func TestRememberAboutTheOwnerOfAServerThatWasNotToldTheName(t *testing.T) {
	for _, c := range []struct{ name, lang, page, body string }{
		{"who I am", "English", "me/who-i-am.md", "# Who I am\n\nAlice Bianchi, born in 1990, a developer.\n"},
		{"chi sono", "Italian", "io/chi-sono.md", "---\nkind: entity\nis: owner\n---\n# Chi sono\n\nAlice Bianchi, nata nel 1990, sviluppatrice.\n"},
		{"first run", "English", "me/about-alice.md", "# About the owner\n\nA developer.\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newLangRig(t, c.lang, func(c *Config) { c.Owner = "" })
			seedPage(t, r, c.page, c.body)
			for i, about := range []string{"Alice", "alice"} {
				if out := rememberAbout(t, r, "Likes tea "+strings.Repeat("x", i), about); out["remembered"] != c.page {
					t.Errorf("about %q = %v", about, out)
				}
			}
			// the page made by name before the fix does not win over the owner's own
			seedPage(t, r, "alice.md", "# Alice\n\nMade by an older version.\n")
			if out := rememberAbout(t, r, "Likes coffee", "Alice"); out["remembered"] != c.page {
				t.Errorf("with an old page by name = %v", out)
			}
			// another name, and a word the page only happens to hold, are not the owner
			for about, want := range map[string]string{"Bob": "bob.md", "Developer": "developer.md"} {
				if out := rememberAbout(t, r, "Something about "+about, about); out["remembered"] != want {
					t.Errorf("about %q = %v", about, out)
				}
			}
		})
	}
}

// «me» or «io» is the owner too: the example on the site's home and in the install guide made a page «me» instead.
func TestRememberAboutMeGoesToTheOwnersPage(t *testing.T) {
	for _, c := range []struct {
		lang, self string
		abouts     []string
	}{
		{"English", "me", []string{"me", "Me", "myself", "the owner"}},
		{"Italian", "io", []string{"io", "me", "me stesso", "il proprietario", "Io"}},
	} {
		t.Run(c.lang, func(t *testing.T) {
			r := aliceBianchiRig(t, c.lang)
			seedPage(t, r, c.self+"/about-alice.md", "# Alice Bianchi\n\nWho I am.\n")
			for i, about := range c.abouts {
				out := rememberAbout(t, r, "Prefers short answers "+strings.Repeat("x", i), about)
				if out["remembered"] != c.self+"/about-alice.md" {
					t.Errorf("about %q = %v", about, out)
				}
			}
			for _, p := range []string{"me.md", "io.md", "myself.md", c.self + "/me.md", c.self + "/io.md"} {
				if pageText(t, r, p) != "" {
					t.Errorf("a page %s was made", p)
				}
			}
		})
	}
}
