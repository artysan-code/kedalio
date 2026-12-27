package mcp

import (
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
