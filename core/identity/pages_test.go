package identity

import (
	"net/url"
	"strings"
	"testing"
)

// A client on the web at full is the owner: the page says it, what tells its writes apart, and where to give it less.
func TestThePagesSayAWebClientDoesEverythingAndCanBeNarrowed(t *testing.T) {
	for lang, want := range map[string][]string{
		"en": {"read and change everything", "on your computer", "signed as coming from the web", "/access"},
		"it": {"leggere e cambiare tutto", "sul tuo computer", "firmato come venuto dal web", "/access"},
	} {
		for _, w := range want {
			if got := t_(lang, "mayCloud"); !strings.Contains(got, w) {
				t.Errorf("%s does not say %q: %s", lang, w, got)
			}
		}
	}
}

// Before saying yes the owner reads, in plain words, what the client will be able to do; it depends on where it runs.
func TestThePagesSayWhatAClientMayDo(t *testing.T) {
	remote := url.Values{"redirect_uri": {"https://claude.ai/api/mcp/auth_callback"}}
	local := url.Values{"redirect_uri": {"http://127.0.0.1:41234/callback"}}
	for _, lang := range []string{"en", "it"} {
		for name, page := range map[string]func(url.Values) string{
			"consent": func(p url.Values) string { return consentPage(lang, "Claude", p) },
			"pair":    func(p url.Values) string { return pairPage(lang, "Claude", p, "", false) },
		} {
			if got := shown(page(remote)); !strings.Contains(got, t_(lang, "mayCloud")) || strings.Contains(got, t_(lang, "mayLocal")) {
				t.Errorf("%s %s, from the web: %s", lang, name, got)
			}
			if got := shown(page(local)); !strings.Contains(got, t_(lang, "mayLocal")) || strings.Contains(got, t_(lang, "mayCloud")) {
				t.Errorf("%s %s, on this computer: %s", lang, name, got)
			}
		}
	}
	got := accessPage("en", []ClientInfo{{ID: "a", Name: "Claude", Remote: true, Scope: ScopeFull}, {ID: "b", Name: "Claude Code", Scope: ScopeFull}, {ID: "c", Name: "Phone", Remote: true, Scope: ScopeInbox}})
	if n := strings.Count(got, "full: reads and changes everything"); n != 2 {
		t.Errorf("/access says it of %d clients at full, want both", n)
	}
	for _, want := range []string{"full: reads and changes everything", "inbox: reads, leaves notes"} {
		if !strings.Contains(strings.ReplaceAll(got, "&#39;", "'"), want) {
			t.Errorf("/access does not say %q", want)
		}
	}
}

// shown is the page without the strings its script carries, which are the whole catalogue.
func shown(page string) string {
	before, _, _ := strings.Cut(page, `<script type="application/json"`)
	return before
}

// Who has a code in hand needs the field and nothing else: it comes before how to get one, and that says whom to ask.
func TestThePagesThatTakeACodeStartWithIt(t *testing.T) {
	for name, page := range map[string]string{
		"pair": pairPage("it", "Claude", url.Values{"redirect_uri": {"https://claude.ai/api/mcp/auth_callback"}}, "", true), "setup": setupPage("it", true),
	} {
		p := shown(page)
		field, ask, command := strings.Index(p, `id="code"`), strings.Index(p, "Chiediglielo"), strings.Index(p, `id="cmd"`)
		if field < 0 || ask < field || command < ask {
			t.Errorf("%s: field at %d, whom to ask at %d, the command at %d", name, field, ask, command)
		}
		for _, id := range []string{"copy", "cmd", "code", "create", "error"} {
			if n := strings.Count(p, `id="`+id+`"`); n != 1 {
				t.Errorf("%s: %d elements with id %s", name, n, id)
			}
		}
	}
	if p := shown(setupPage("it", false)); !strings.Contains(p, "kedalio-core pair -passkey") {
		t.Errorf("setup does not say its command: %s", p)
	}
}

// t_ is a text as a page carries it.
func t_(lang, key string) string { return t(lang, key, nil) }

// What went wrong is said once, beside the field when the page has one.
func TestAnErrorHasOnePlace(t *testing.T) {
	for name, p := range map[string]string{
		"pair": pairPage("en", "Claude", nil, "", false), "setup": setupPage("en", false), "consent": consentPage("en", "Claude", nil), "sign-in": signInPage("en", "", true),
	} {
		if n := strings.Count(p, `id="error"`); n != 1 {
			t.Errorf("%s: %d places for an error", name, n)
		}
	}
	if p := pairPage("en", "Claude", nil, "", false); strings.Index(p, `id="error"`) < strings.Index(p, `for="code"`) {
		t.Error("the error is not beside the code's field")
	}
}
