package projects

import (
	"context"
	"slices"
	"strings"
	"testing"

	"kedalio/core/db"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if err := Migrate(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	return New(d)
}

func TestSameRemoteIsOneStringForEveryForm(t *testing.T) {
	want := "git.example.com/acme/site"
	for _, in := range []string{
		"git@git.example.com:acme/site.git", "https://git.example.com/acme/site", "https://user:pw@git.example.com/acme/site.git/",
		"ssh://git@git.example.com:2222/acme/site.git", "HTTPS://GIT.EXAMPLE.COM/Acme/Site",
	} {
		if got := SameRemote(in); got != want {
			t.Errorf("%s -> %s", in, got)
		}
	}
	if RepoAddress("git@git.example.com:acme/site.git") != "https://git.example.com/acme/site" || RepoAddress("nonsense") != "" {
		t.Error("repo address")
	}
}

func TestResolveTakesTheDeepestFolderThenTheRepo(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	for _, p := range []struct{ kind, value, path string }{
		{"folder", "/h/work/acme", "work/acme"}, {"folder", "/h/work/acme/site", "work/acme/site"},
		{"repo", "https://git.example.com/acme/other", "work/acme/other"},
	} {
		if err := s.AddPlace(ctx, p.path, p.kind, p.value, ""); err != nil {
			t.Fatal(err)
		}
	}
	for dir, want := range map[string]string{"/h/work/acme/site/src": "work/acme/site", "/h/work/acme/docs": "work/acme", "/h/work/acmeX": "", "/h/work/acme/": "work/acme"} {
		if got, _ := s.Resolve(ctx, dir, ""); got != want {
			t.Errorf("%s -> %q, want %q", dir, got, want)
		}
	}
	if got, _ := s.Resolve(ctx, "/elsewhere", "git@git.example.com:acme/other.git"); got != "work/acme/other" {
		t.Errorf("by repo: %q", got)
	}
}

func TestProposeFromTheFolderAndTheRemote(t *testing.T) {
	known := map[string]bool{"work/acme": true}
	for _, c := range []struct {
		dir, remote, want, why string
	}{
		{"/h/work/acme/shop", "", "work/acme/shop", "path"},
		{"/h/work/acme/shop/shop-api", "", "work/acme/shop", "path"},
		{"/h/work/acme", "", "work/acme", "path"},
		{"/h/code/blog", "git@git.example.com:me/Blog.git", "personal/blog", "name"},
		{"/h", "", "", ""},
		{"/h/work", "", "", ""},
	} {
		p := Propose(c.dir, c.remote, known, nil)
		switch {
		case c.want == "" && p != nil:
			t.Errorf("%s: %v", c.dir, p)
		case c.want != "" && (p == nil || p.Path != c.want || p.Why != c.why):
			t.Errorf("%s: %v, want %s", c.dir, p, c.want)
		}
	}
	held := map[string]string{"git.example.com/me/blog": "personal/journal"}
	if p := Propose("/h/code/blog", "https://git.example.com/me/blog", map[string]bool{"personal/journal": true}, held); p == nil || p.Path != "personal/journal" || p.Why != "remote" || !p.Exists {
		t.Errorf("by remote: %v", p)
	}
}

func TestNearbyOrdersAncestorsSiblingsChildren(t *testing.T) {
	known := []string{"work", "work/acme", "work/acme/api", "work/acme/site/blog", "work/zed/x", "personal/a"}
	got := Nearby("work/acme/site", known, 3)
	if !slices.Equal(got, []string{"work/acme", "work", "work/acme/api"}) {
		t.Errorf("%v", got)
	}
}

func TestSettingsInheritDownThePathAndNullClears(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if err := s.SetSetting(ctx, "work/acme", "session", []byte(`{"mode":"work"}`)); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.SettingOf(ctx, "work/acme/site", "session"); got.Origin != "work/acme" || string(got.Value) != `{"mode":"work"}` {
		t.Errorf("%+v", got)
	}
	if got, _ := s.SettingOf(ctx, "work/acme", "session"); got.Origin != "own" {
		t.Errorf("%+v", got)
	}
	if got, _ := s.SettingOf(ctx, "personal/x", "session"); got.Origin != "default" || string(got.Value) != "null" {
		t.Errorf("%+v", got)
	}
	_ = s.SetSetting(ctx, "work/acme", "session", []byte("null"))
	if got, _ := s.SettingOf(ctx, "work/acme/site", "session"); got.Origin != "default" {
		t.Errorf("%+v", got)
	}
}

func TestIgnoredFoldersAndRepoRefusal(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_ = s.Ignore(ctx, "/h/tmp/")
	if ok, _ := s.Ignored(ctx, "/h/tmp"); !ok {
		t.Error("ignored")
	}
	if err := s.SetRepo(ctx, "a", "https://git.example.com/x/y"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRepo(ctx, "b", "https://git.example.com/x/y"); err == nil {
		t.Error("a repository is one project's")
	}
	if err := s.SetBranch(ctx, "nope", "main"); err == nil {
		t.Error("a branch needs a repository")
	}
}

func places(t *testing.T, s *Store) []string {
	t.Helper()
	ps, err := s.Places(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range ps {
		out = append(out, p.Path+" "+p.Kind+" "+p.Value)
	}
	return out
}

func TestUnignoreForgetsTheFolderOnly(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_ = s.Ignore(ctx, "/h/a")
	_ = s.Ignore(ctx, "/h/b")
	if err := s.Unignore(ctx, "/h/a/"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.Ignored(ctx, "/h/a"); ok {
		t.Error("a is still ignored")
	}
	if ok, _ := s.Ignored(ctx, "/h/b"); !ok {
		t.Error("b lost its ignore")
	}
}

func TestMovePlacesTakesTheExactPlaceAndRefusesWhatIsNone(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_ = s.AddPlace(ctx, "work/a", KindFolder, "/h/work/a", "")
	_ = s.AddPlace(ctx, "work/a", KindFolder, "/h/work/a/sub", "")
	_ = s.AddPlace(ctx, "work/a", KindRepo, "git.example.com/x/a", "main")
	_ = s.Ignore(ctx, "/h/work/a/sub")

	from, moved, err := s.MovePlaces(ctx, "/h/work/a/sub/", "", "work/b")
	if err != nil || from != "work/a" || len(moved) != 1 || moved[0].Value != "/h/work/a/sub" {
		t.Fatalf("from %q moved %v err %v", from, moved, err)
	}
	want := []string{"work/a folder /h/work/a", "work/a repo git.example.com/x/a", "work/b folder /h/work/a/sub"}
	if got := places(t, s); !slices.Equal(got, want) {
		t.Errorf("places %v", got)
	}
	if ok, _ := s.Ignored(ctx, "/h/work/a/sub"); ok {
		t.Error("a moved folder keeps its ignore")
	}
	if _, _, err := s.MovePlaces(ctx, "/h/work/a/sub/deeper", "", "work/b"); err == nil {
		t.Error("a folder that only lies under a place is no place")
	}
	if _, _, err := s.MovePlaces(ctx, "", "https://git.example.com/x/a.git", "work/b"); err != nil {
		t.Errorf("the repository is found by its remote: %v", err)
	}
	if _, _, err := s.MovePlaces(ctx, "", "", "work/b"); err == nil {
		t.Error("neither dir nor repo")
	}
}

func TestMovePlacesRefusesPlacesOfTwoProjects(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_ = s.AddPlace(ctx, "work/a", KindFolder, "/h/work/a", "")
	_ = s.AddPlace(ctx, "work/c", KindRepo, "git.example.com/x/c", "")
	if _, _, err := s.MovePlaces(ctx, "/h/work/a", "git.example.com/x/c", "work/b"); err == nil {
		t.Error("two projects, one call")
	}
	if got := places(t, s); len(got) != 2 || got[0] != "work/a folder /h/work/a" {
		t.Errorf("nothing moves on a refusal: %v", got)
	}
}

func TestDetachDeletesTheExactPlaces(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_ = s.AddPlace(ctx, "work/a", KindFolder, "/h/work/a", "")
	_ = s.AddPlace(ctx, "work/a", KindRepo, "git.example.com/x/a", "")
	gone, err := s.Detach(ctx, "/h/work/a", "git@git.example.com:x/a.git")
	if err != nil || len(gone) != 2 {
		t.Fatalf("gone %v err %v", gone, err)
	}
	if got := places(t, s); len(got) != 0 {
		t.Errorf("left %v", got)
	}
	if _, err := s.Detach(ctx, "/h/work/a", ""); err == nil {
		t.Error("detaching what is no place")
	}
}

func TestRenameMovesPlacesAndSettingsInOneStep(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_ = s.AddPlace(ctx, "work/a", KindFolder, "/h/work/a", "")
	_ = s.AddPlace(ctx, "work/a", KindRepo, "git.example.com/x/a", "main")
	_ = s.AddPlace(ctx, "work/a/sub", KindFolder, "/h/work/a/sub", "")
	_ = s.SetSetting(ctx, "work/a", "base", []byte(`"main"`))
	_ = s.SetSetting(ctx, "work/a/sub", "base", []byte(`"dev"`))
	_ = s.Ignore(ctx, "/h/work/a")

	np, ns, err := s.CheckRename(ctx, "work/a", "work/b")
	if err != nil || np != 2 || ns != 1 {
		t.Fatalf("check %d %d %v", np, ns, err)
	}
	np, ns, err = s.Rename(ctx, "work/a", "work/b")
	if err != nil || np != 2 || ns != 1 {
		t.Fatalf("rename %d %d %v", np, ns, err)
	}
	want := []string{"work/a/sub folder /h/work/a/sub", "work/b folder /h/work/a", "work/b repo git.example.com/x/a"}
	if got := places(t, s); !slices.Equal(got, want) {
		t.Errorf("places %v", got)
	}
	if v, _ := s.SettingOf(ctx, "work/b", "base"); string(v.Value) != `"main"` || v.Origin != "own" {
		t.Errorf("setting %v", v)
	}
	if v, _ := s.SettingOf(ctx, "work/a/sub", "base"); string(v.Value) != `"dev"` {
		t.Errorf("a sub-project keeps its own: %v", v)
	}
	if ok, _ := s.Ignored(ctx, "/h/work/a"); ok {
		t.Error("a moved folder keeps its ignore")
	}
	// run again: nothing is left at the old path
	if np, ns, err = s.Rename(ctx, "work/a", "work/b"); err != nil || np != 0 || ns != 0 {
		t.Errorf("again %d %d %v", np, ns, err)
	}
}

func TestCheckRenameNamesTheConflict(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_ = s.AddPlace(ctx, "work/a", KindRepo, "git.example.com/x/a", "")
	_ = s.AddPlace(ctx, "work/b", KindRepo, "git.example.com/x/b", "")
	if _, _, err := s.CheckRename(ctx, "work/a", "work/b"); err == nil || !strings.Contains(err.Error(), "repository") {
		t.Errorf("two repositories: %v", err)
	}
	if _, _, err := s.CheckRename(ctx, "work/a", "work/a"); err == nil {
		t.Error("same path")
	}
	s = newStore(t)
	_ = s.AddPlace(ctx, "work/a", KindFolder, "/h/a", "")
	_ = s.SetSetting(ctx, "work/a", "base", []byte(`"x"`))
	_ = s.SetSetting(ctx, "work/b", "base", []byte(`"y"`))
	if _, _, err := s.CheckRename(ctx, "work/a", "work/b"); err == nil || !strings.Contains(err.Error(), "base") {
		t.Errorf("a setting both have: %v", err)
	}
	if _, ns, err := s.Rename(ctx, "work/a", "work/b"); err == nil || ns != 0 {
		t.Errorf("rename checks too: %d %v", ns, err)
	}
	if got := places(t, s); len(got) != 1 || got[0] != "work/a folder /h/a" {
		t.Errorf("nothing changed on a refusal: %v", got)
	}
}
