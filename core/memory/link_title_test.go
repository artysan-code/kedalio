package memory

import "testing"

// People, clients and places have names with spaces; a page's file name has none. A link written with the title must
// reach the page, or every «about» of a task is a link to nowhere.
func TestALinkByTitleReachesThePage(t *testing.T) {
	s, _ := memStore(t)
	must(s.Write(ctx, "clients/two-moons-brewery.md", "# Two Moons Brewery\n\nLabels for their beers.", "alice"))
	must(s.Write(ctx, "tasks/t-20261221-aaaaaa.md", "# Send the drafts\n\n## Relations\n\n- about [[Two Moons Brewery]]", "alice"))
	if out := must(s.Links(ctx, "tasks/t-20261221-aaaaaa.md", nil)).Out; len(out) != 1 || out[0].Path != "clients/two-moons-brewery.md" {
		t.Errorf("out %+v", out)
	}
	if back := must(s.Links(ctx, "clients/two-moons-brewery.md", nil)).Back; len(back) != 1 {
		t.Errorf("back %v", back)
	}
}

func TestALinkByTitleNeverGuesses(t *testing.T) {
	s, _ := memStore(t)
	must(s.Write(ctx, "a/one.md", "# The Same Title\n\nFirst.", "alice"))
	must(s.Write(ctx, "b/two.md", "# The Same Title\n\nSecond.", "alice"))
	must(s.Write(ctx, "c/alice.md", "# Bob\n\nA page that is called like another one's file.", "alice"))
	must(s.Write(ctx, "c/bob.md", "# Robert\n\nBob himself.", "alice"))
	must(s.Write(ctx, "tasks/t-20261221-bbbbbb.md", "# Call the bank", "alice"))
	must(s.Write(ctx, "web/shop.website.md", "# My Website\n\nA page of the owner's own folder web.", "alice"))
	must(s.Write(ctx, "web/a-shop.web.md", "# The Baker\n\nSaid in web chats.", "alice"))
	r := must(s.Resolver(ctx))
	for in, want := range map[string]string{
		"The Same Title": "",         // two pages: none
		"Bob":            "c/bob.md", // a file name wins over a title
		"Call the bank":  "",         // a task is linked by its id
		"x/Robert":       "",         // a path is a path
		"My Website":     "web/shop.website.md",
		"The Baker":      "", // a web chat's page answers to no title
		" robert ":       "c/bob.md",
	} {
		if got := r(in); got != want {
			t.Errorf("resolve(%q) = %q, want %q", in, got, want)
		}
	}
}
