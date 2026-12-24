package mcp

import (
	"fmt"
	"strings"
	"testing"
)

// A link and an `about` find a page by its title too. No page a web chat writes on may answer to a name that is not its
// own: what is told at home would land there, and the owner's links would lead nowhere.
func TestAWebPageAnswersToNoTitleButItsOwn(t *testing.T) {
	r, cloud, local, _ := webRig(t, true)
	path := remember(t, cloud, "The shop opens at nine", "a shop")["remembered"].(string)
	was := pageText(t, r, path)
	for _, title := range []string{"Rossi Srl", "Roof", "Alice Bianchi"} {
		body := strings.Replace(was, "\n# ", "\n # ", 1) + "\n# " + title + "\n"
		if out, failed := call(t, cloud, "memory_write", map[string]any{"op": "write", "path": path, "base_rev": 1, "body": body}); !denied(out, failed) {
			t.Errorf("a second title went in: %s: %v", title, out)
		}
	}
	// however it came to be called so, it does not take the name
	seedPage(t, r, path, strings.Replace(was, "A shop (from the web)", "Rossi Srl", 1))
	if got := remember(t, local, "Pays at thirty days", "Rossi Srl")["remembered"]; got == path {
		t.Errorf("a fact told at home went to %v", got)
	}
}

func TestAnOpenedPageTakesNoTitleOfTheOwners(t *testing.T) {
	r, cloud, _, _ := webRig(t, true)
	seedPage(t, r, "projects/work/two-moons.md", "# Two Moons Brewery\n\nLabels for their beers.\n")
	for _, title := range []string{"Two Moons Brewery", "two moons brewery", "Alice Bianchi", "Alice"} {
		page := "# " + title + "\n\nWhat Bob wrote down.\n"
		for _, args := range []map[string]any{
			{"op": "write", "path": "people/bob/new.md", "base_rev": 0, "body": page},
			{"op": "write", "path": "people/bob/plan.md", "base_rev": 1, "body": page},
			{"op": "edit", "path": "people/bob/plan.md", "find": "# Plan of Bob", "replace": "# " + title},
		} {
			if out, failed := call(t, cloud, "memory_write", args); !denied(out, failed) {
				t.Errorf("%v went in: %v", args, out)
			}
		}
	}
	// nor one that home would read as such a title
	seedPage(t, r, "notes/atlas.md", "# Atlas Plan\n\nOne.\n")
	seedPage(t, r, "projects/work/atlas-2.md", "# Atlas Plan\n\nTwo.\n")
	seedPage(t, r, "me/about-carla.md", "# Carla Verdi\n\nCarla keeps the books.\n")
	seedPage(t, r, "projects/work/heron/card.md", "# Where we stopped\n\nLast time: the form.\n")
	for i, title := range []string{"heron", "work/heron", "Heron", "Me", "Myself", "Io", "Carla", "Two Moons", "Two Moons Brewery.", "Two\u00a0Moons Brewery", "Two Moons Brewery ##", "Atlas Plan", "two-moons", "boss"} {
		args := map[string]any{"op": "write", "path": fmt.Sprintf("people/bob/new-%d.md", i), "base_rev": 0, "distinct": true, "body": "# " + title + "\n\nWhat Bob wrote down.\n"}
		if out, failed := call(t, cloud, "memory_write", args); !denied(out, failed) {
			t.Errorf("%q went in: %v", title, out)
		}
	}
	mustCall(t, cloud, "memory_write", map[string]any{"op": "edit", "path": "people/bob/plan.md", "find": "# Plan of Bob", "replace": "# Bob's plan"})
	for _, file := range []string{"me", "heron", "two-moons-brewery", "carla", "atlas-plan"} {
		args := map[string]any{"op": "write", "path": "people/bob/" + file + ".md", "base_rev": 0, "distinct": true, "body": "# Lab hours\n\nWhat Bob wrote down.\n"}
		if out, failed := call(t, cloud, "memory_write", args); !denied(out, failed) {
			t.Errorf("a file called %s went in: %v", file, out)
		}
	}
	for _, about := range []string{"people/bob/Two Moons Brewery", "people/bob/Atlas Plan", "people/bob/me"} {
		if got := remember(t, cloud, "It slips a week", about)["remembered"].(string); !isWebPage(got) {
			t.Errorf("a fact about %s made %s", about, got)
		}
	}
	if got := remember(t, cloud, "Opens at nine", "people/bob/library")["remembered"]; got != "people/bob/library.md" {
		t.Errorf("a page of Bob's own: %v", got)
	}
	mustCall(t, cloud, "memory_write", map[string]any{"op": "write", "path": "people/bob/lab.md", "base_rev": 0, "body": "# Lab hours\n\nWhen the lab is open.\n"})
}

func TestTheUpkeepReadsNoWebPageByAnotherNameOfIt(t *testing.T) {
	_, cloud, local, up := webRig(t, false)
	remember(t, cloud, "Carol likes zanzibar", "Carol")
	for _, name := range []string{"carol.web", "Carol (from the web)", "web/people/carol.web"} {
		for _, args := range []map[string]any{{"path": name}, {"path": name, "authors": true}, {"path": name, "rev": 1}} {
			if out, failed := call(t, up, "memory_read", args); !failed || strings.Contains(toJSON(out), "zanzibar") {
				t.Errorf("%v: %v", args, out)
			}
		}
	}
	if out := toJSON(mustCall(t, local, "memory_read", map[string]any{"path": "carol.web"})); !strings.Contains(out, "zanzibar") {
		t.Errorf("at home: %s", out)
	}
}
