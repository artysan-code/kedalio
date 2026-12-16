package mcp

import (
	"encoding/json"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"strings"
	"testing"
)

const skillOrigin = "---\norigin: worked on a shop's ads, confirmed by the owner 2026-12-16\n---\n"

func skillBody(title, extra string) string {
	return skillOrigin + "# " + title + "\n\nHow to run paid ads that bring leads, and when to use it.\n\n" + extra + "\n"
}

func writeSkill(t *testing.T, s *sdk.ClientSession, path, body string) (map[string]any, bool) {
	t.Helper()
	out, failed := call(t, s, "memory_write", map[string]any{"op": "write", "path": path, "base_rev": 0, "body": body})
	return out, failed || out["refused"] == true
}

func problems(out map[string]any) string {
	b, _ := json.Marshal(out)
	return string(b)
}

func TestSkillAboutASubjectIsKeptAndCitesNamesAndResults(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	// the people and clients it names are in the memory: a skill may cite them
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "people/anna-rossi.md", "base_rev": 0,
		"body": "---\nkind: entity\nis: person\n---\n# Anna Rossi\n\nTaught the ads method.\n"})
	body := skillBody("Paid ads for lead generation", "Anna Rossi's method raised earnings by 20%, tried on 10,000 leads of a client (10.000 contacts, 1,000,000 views, +20% sales).")
	out, failed := writeSkill(t, s, "skills/paid-ads.md", body)
	if failed {
		t.Fatalf("a skill citing a person and results was refused: %v", out)
	}
	doc, err := r.store.Get(ctx, "skills/paid-ads.md")
	if err != nil || doc == nil || doc.Kind != "concept" || !strings.Contains(doc.Body, "is: skill") {
		t.Fatalf("kind of a skill = %+v, %v", doc, err)
	}
}

func TestSkillTitledAsAnEntityIsRefusedWithAdvice(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "people/anna-rossi.md", "base_rev": 0,
		"body": "---\nkind: entity\nis: person\naka: [Annie]\n---\n# Anna Rossi\n\nTaught the ads method.\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "clients/acme.md", "base_rev": 0,
		"body": "# Acme Inc.\n\nA client.\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "work/shop-site", "base_rev": 0,
		"body": "# work/shop-site\n\nThe shop's site.\n"})
	for _, title := range []string{"Anna Rossi", "annie", "ACME, Inc", "Shop Site"} {
		out, failed := writeSkill(t, s, "skills/x-"+norm(title)+".md", skillBody(title, ""))
		if !failed || !strings.Contains(problems(out), "subject") || !strings.Contains(problems(out), "Name the subject") {
			t.Errorf("%q: failed=%v %v", title, failed, out)
		}
	}
	// the file name counts as a title too
	if out, failed := writeSkill(t, s, "skills/anna-rossi.md", skillBody("Ads for leads", "")); !failed {
		t.Errorf("a file named for a person was written: %v", out)
	}
	// a title that holds the name among other words is a subject
	if out, failed := writeSkill(t, s, "skills/ads-anna.md", skillBody("Anna Rossi's ads method", "")); failed {
		t.Errorf("a subject that cites a name was refused: %v", out)
	}
	// the same title outside the skills area is a normal page
	if out, failed := writeSkill(t, s, "notes/anna-rossi.md", "# Anna Rossi\n\nNotes.\n"); failed {
		t.Errorf("outside the area: %v", out)
	}
}

func TestSkillNeedsItsOriginAndKeepsNoPrivateData(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	if out, failed := writeSkill(t, s, "skills/a.md", "# Paid ads\n\nHow to run ads.\n"); !failed || !strings.Contains(problems(out), "origin") {
		t.Errorf("no origin: %v", out)
	}
	for name, extra := range map[string]string{
		"an e-mail address":           "Ask anna.rossi@example.com for the template.",
		"a phone number":              "Call +39 347 123 4567 for it.",
		"a phone number2":             "Call 347 123 4567 for it.",
		"a bank account or tax code":  "Pay to IT60 X054 2811 1010 0000 0123 456 first.",
		"a bank account or tax code2": "Code RSSMRA85T10A562S is hers.",
		"lines of a chat":             "12/10/2026, 14:32 - Anna: ok\n12/10/2026, 14:33 - Marco: sure\n12/10/2026, 14:35 - Anna: done",
	} {
		out, failed := writeSkill(t, s, "skills/p-"+norm(name)+".md", skillBody("Ads "+name, extra))
		want := strings.TrimRight(name, "2")
		if !failed || !strings.Contains(problems(out), want) {
			t.Errorf("%s: failed=%v %v", name, failed, out)
		}
	}
	// numbers are not phone numbers
	ok := skillBody("Ads numbers", "Raised sales by +20%, from 10.000 to 100.000.000 views, 3.500.000.000 euro, +2000 3000 leads.")
	if out, failed := writeSkill(t, s, "skills/numbers.md", ok); failed {
		t.Errorf("numbers refused: %v", out)
	}
}

func TestSkillAlreadyThereCanBeEditedIntoShape(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	// a page the old code let in, with a flaw in the title: editing the text does not bring the flaw again
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "clients/acme.md", "base_rev": 0, "body": "# Acme\n\nA client.\n"})
	if _, err := r.store.Write(ctx, "skills/acme.md", skillBody("Acme", ""), "owner"); err != nil {
		t.Fatal(err)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "edit", "path": "skills/acme.md", "find": "when to use it.", "replace": "when to use it, always."})
}
