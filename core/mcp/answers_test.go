package mcp

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// An answer is the one text every client gives the model at the moment it needs it: it carries what the next step takes.

func TestSessionStartNamesTheProjectsTasksInProgress(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	mustCall(t, s, "tasks_save", map[string]any{"title": "Finish the order form", "project": "work/bakery", "status": "doing", "steps_add": []string{"Try it", "Put it online"}})
	mustCall(t, s, "tasks_save", map[string]any{"title": "Take the photos", "project": "work/bakery"})
	mustCall(t, s, "tasks_save", map[string]any{"title": "Paint the fence", "status": "doing"})
	own := mustCall(t, s, "session_start", map[string]any{"project": "work/bakery"})["own"].(map[string]any)
	doing := fmt.Sprint(own["doing"])
	if !strings.Contains(doing, "Finish the order form · 0/2") || strings.Contains(doing, "photos") || strings.Contains(doing, "fence") {
		t.Errorf("own = %v", own)
	}
	// one due today is said once, and what is empty is left out
	id := strings.Fields(strings.Trim(doing, "[]"))[0]
	today := mustCall(t, s, "session_start", map[string]any{})["today"]
	mustCall(t, s, "tasks_save", map[string]any{"id": id, "due": today})
	own = mustCall(t, s, "session_start", map[string]any{"project": "work/bakery"})["own"].(map[string]any)
	if own["doing"] != nil || !strings.Contains(fmt.Sprint(own["today"]), "Finish the order form") {
		t.Errorf("own = %v", own)
	}
}

func TestAListThatFindsNoWordSaysWhatIsOpen(t *testing.T) {
	s := newRig(t, nil).session(t)
	mustCall(t, s, "tasks_save", map[string]any{"title": "Call the plumber"})
	out := mustCall(t, s, "tasks_list", map[string]any{"text": "idraulico"})
	note, _ := out["note"].(string)
	if out["count"] != 0.0 || !strings.Contains(note, "«idraulico»") || !strings.Contains(fmt.Sprint(out["open"]), "Call the plumber") {
		t.Errorf("a search that found nothing = %v", out)
	}
	if out := mustCall(t, s, "tasks_list", map[string]any{"text": "plumber"}); out["note"] != nil || out["open"] != nil {
		t.Errorf("a search that found something = %v", out)
	}
	if out := mustCall(t, s, "tasks_list", map[string]any{"stage": "review"}); out["note"] != nil {
		t.Errorf("a list with no text = %v", out)
	}
}

// A question in one language about pages written in another finds no word of theirs: an empty answer read as «it is not
// known», and the assistant said so.
func TestARecallThatFindsNoWordSaysHowWordsAreMatched(t *testing.T) {
	s := newRig(t, nil).session(t)
	ask := func(args map[string]any) string {
		return fmt.Sprint(mustCall(t, s, "memory_recall", args)["notes"])
	}
	if got := ask(map[string]any{"query": "dentista"}); strings.Contains(got, "English") {
		t.Errorf("an empty memory sends to ask again: %s", got)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/bakery.md", "body": "# Bakery\n\nThe site of the bakery.\n\n- The data stays in SQLite.\n"})
	for _, args := range []map[string]any{{"query": "panetteria dove teniamo le cose"}, {"query": "panetteria", "mode": "search"}} {
		if got := ask(args); !strings.Contains(got, "written in English") || !strings.Contains(got, "memory_list") {
			t.Errorf("%v: notes = %s", args, got)
		}
	}
	if got := ask(map[string]any{"query": "bakery"}); strings.Contains(got, "written in English") {
		t.Errorf("a recall that found the page = %s", got)
	}
}

func TestSessionStartSaysWhichPageTheProjectHas(t *testing.T) {
	s := newOpsRig(t).session(t)
	if got := mustCall(t, s, "session_start", map[string]any{"project": "bakery"}); got["page"] != nil {
		t.Errorf("a project with no page has one: %v", got["page"])
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/bakery.md", "body": "# Bakery\n\nThe site of the bakery.\n"})
	if got := mustCall(t, s, "session_start", map[string]any{"project": "bakery"}); got["page"] != "projects/bakery.md" {
		t.Errorf("page = %v", got["page"])
	}
}

func TestRememberShowsWhatThePageSaidAboutTheSameThing(t *testing.T) {
	s := newRig(t, nil).session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "people/bruno.md",
		"body": "# Bruno\n\nBruno is a friend from the climbing gym.\n\n- Vegetarian, allergic to walnuts.\n- Works at Acme as a baker.\n"})
	out := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "Bruno", "text": "Bruno now works at Example Corp"})
	if said := fmt.Sprint(out["page_says"]); !strings.Contains(said, "Works at Acme") || strings.Contains(said, "walnuts") || strings.Contains(said, "climbing") {
		t.Errorf("page_says = %v", out["page_says"])
	}
	if hint, _ := out["hint"].(string); !strings.Contains(hint, "op edit") {
		t.Errorf("hint = %q", hint)
	}
	// a fact about something else on the same page has nothing beside it
	if out := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "Bruno", "text": "His birthday is on 3 May"}); out["page_says"] != nil || out["hint"] != nil {
		t.Errorf("a new subject = %v", out)
	}
	// so has the first line of a new page
	if out := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "Carol", "text": "Carol works at Acme"}); out["page_says"] != nil {
		t.Errorf("a new page = %v", out)
	}
}

func TestAPasswordSaidInWordsIsNeverKept(t *testing.T) {
	secrets := []string{
		"The office alarm code is 4471",
		"Office alarm code: 4471. Admin password: blue otter seven.",
		"the admin password is blue otter seven",
		"La password del wifi dell'ufficio è Fragola2024!",
		"password wifi: fragola e panna",
		"Il PIN della carta è 8841",
		"Il codice dell'allarme è 4471",
		"El código de la alarma es 4471, la contraseña es girasol-99",
		"Le mot de passe est soleil2026",
		"Das Passwort ist Sommer!26",
		"A senha do cofre é 9921",
		"The safe's combination is 12-34-56",
	}
	fine := []string{
		"The wifi password is in the company vault",
		"Password: ask Marta",
		"La password del wifi è nel gestore delle password",
		"The admin password is changed every month",
		"We decided that passwords are at least 14 characters",
		"The error code is 4471",
		"Il codice postale è 40121",
		"The password reset page is slow",
		"Password rules: twelve characters, no reuse",
		"The alarm code was changed on 3 May 2026",
		"PIN: kept in 1Password",
		"Le mot de passe est dans le coffre",
		"The discount code is SPRING26",
		"SMTP_PASSWORD=chiave nel file sops",
		"pin: exact versions only",
		"Password dimenticata: aggiungere il flusso con la mail di conferma",
		"The password is checked against the list of the leaked ones",
	}
	for _, x := range secrets {
		if !spokenSecret(x) {
			t.Errorf("kept: %q", x)
		}
	}
	for _, x := range fine {
		if spokenSecret(x) {
			t.Errorf("refused: %q", x)
		}
	}
	s := newRig(t, nil).session(t)
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"memory_write", map[string]any{"op": "remember", "about": "me", "text": secrets[0]}},
		{"memory_write", map[string]any{"op": "append", "where": "inbox", "text": secrets[2]}},
		{"memory_write", map[string]any{"op": "write", "path": "home/wifi.md", "body": "# Wifi\n\nThe wifi of the office.\n\n- " + secrets[3] + "\n"}},
		{"tasks_save", map[string]any{"title": "Tell Marta the wifi", "notes": secrets[3]}},
		{"tasks_save", map[string]any{"title": "Tell Marta the wifi", "log": secrets[4]}},
	} {
		out, failed := call(t, s, c.tool, c.args)
		if said := fmt.Sprint(out); !failed && out["refused"] != true || !strings.Contains(said, "where it is kept") && !strings.Contains(said, "where the secret is kept") {
			t.Errorf("%s %v = %v", c.tool, c.args, out)
		}
	}
	// a page that says one from before stays editable
	if !newSpokenSecret("- x", "- x\n- "+secrets[0]) || newSpokenSecret("- "+secrets[0], "- "+secrets[0]+"\n- y") {
		t.Error("newSpokenSecret looks at more than what the write brings")
	}
}

// Its text weighs on every conversation of a client that loads all the tools, and with no upkeep token nobody can use it.
func TestTheUpkeepsToolIsListedOnlyWhereThereIsAnUpkeep(t *testing.T) {
	for _, c := range []struct {
		token string
		want  bool
	}{{"", false}, {strings.Repeat("u", minUpkeepToken), true}} {
		r := newRigWith(t, nil, func(cfg *Config) { cfg.Upkeep = &Upkeep{}; cfg.UpkeepToken = c.token })
		if got := slices.Contains(listedTools(t, r.session(t)), "memory_upkeep"); got != c.want {
			t.Errorf("with the token %q memory_upkeep is listed: %v", c.token, got)
		}
	}
}
