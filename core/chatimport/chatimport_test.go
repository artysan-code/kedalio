package chatimport

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"kedalio/core/vault"
)

// Every fixture is invented: the shapes follow what the exports are seen to hold (docs/import-chat.md), the people and
// the words are not anyone's.

const gptChats = `[
 {"id":"c1","title":"Trip to Lisbon","create_time":1712345678.1,"update_time":1712349999.2,"current_node":"n4",
  "mapping":{
   "n0":{"id":"n0","message":null,"parent":null,"children":["n1"]},
   "n1":{"id":"n1","parent":"n0","children":["n2"],"message":{"author":{"role":"system"},"content":{"content_type":"text","parts":[""]},"create_time":1712345678.1,"metadata":{}}},
   "n2":{"id":"n2","parent":"n1","children":["n3","n3b"],"message":{"author":{"role":"user"},"content":{"content_type":"text","parts":["Plan three days in Lisbon for two people who dislike crowds."]},"create_time":1712345679.0,"metadata":{}}},
   "n3b":{"id":"n3b","parent":"n2","children":[],"message":{"author":{"role":"assistant"},"content":{"content_type":"text","parts":["a branch the person did not keep"]},"create_time":1712345681.0,"metadata":{}}},
   "n3":{"id":"n3","parent":"n2","children":["n4"],"message":{"author":{"role":"assistant"},"content":{"content_type":"text","parts":["Day one: Alfama early."]},"create_time":1712345680.0,"metadata":{}}},
   "n4":{"id":"n4","parent":"n3","children":[],"message":{"author":{"role":"user"},"content":{"content_type":"multimodal_text","parts":[{"asset_pointer":"x"},"Thanks, and vegetarian places please."]},"create_time":1712345690.0,"metadata":{}}}
  }},
 {"id":"c2","title":"","create_time":1700000000,"update_time":1700000100,"current_node":"m2",
  "mapping":{
   "m1":{"id":"m1","parent":null,"children":["m2"],"message":{"author":{"role":"user"},"content":{"content_type":"user_editable_context","parts":["custom instructions, not said in the chat"]},"metadata":{}}},
   "m2":{"id":"m2","parent":"m1","children":[],"message":{"author":{"role":"user"},"content":{"content_type":"text","parts":["How do I descale a kettle?"]},"create_time":1700000050,"metadata":{}}}
  }},
 {"id":"c3","title":"Empty","create_time":1,"update_time":2,"current_node":"z","mapping":{"z":{"id":"z","parent":null,"children":[],"message":null}}}
]`

const claudeChats = `[
 {"uuid":"u-1","name":"Garden plan","created_at":"2025-02-01T10:00:00.000000Z","updated_at":"2025-02-03T11:00:00.000000Z",
  "account":{"uuid":"acc"},
  "chat_messages":[
   {"uuid":"m1","sender":"human","text":"Which herbs grow in shade?","created_at":"2025-02-01T10:00:00Z","content":[{"type":"text","text":"Which herbs grow in shade?"}]},
   {"uuid":"m2","sender":"assistant","text":"","content":[{"type":"thinking","thinking":"hidden"},{"type":"text","text":"Mint and parsley."}]}
  ]},
 {"uuid":"u-2","name":"Only the assistant spoke","created_at":"2025-01-01T10:00:00Z","updated_at":"2025-01-01T10:00:00Z",
  "chat_messages":[{"uuid":"m3","sender":"assistant","text":"Hello"}]}
]`

const claudeMemories = `[{"conversations_memory":"## About\n- Lives in a flat with a small balcony\n- Prefers metric units\n\n**Current state**\nWorks on a cookbook. Deadline is in spring.","project_memories":{"p-1":"Purpose: a cookbook of balcony recipes\nKey learnings: readers want short steps"},"account_uuid":"acc"}]`

const claudeProjects = `[{"uuid":"p-1","name":"Balcony cookbook","description":"Recipes for small spaces","prompt_template":"Answer like an editor.","docs":[{"filename":"notes.txt","content":"not imported"}],"creator":{"uuid":"acc"}}]`

const accountJSON = `[{"uuid":"acc","full_name":"Alice Example","email_address":"alice@example.com","verified_phone_number":null}]`

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func keys(items []Item) string {
	var s []string
	for _, it := range items {
		s = append(s, it.Entry())
	}
	return strings.Join(s, "\n")
}

func TestChatGPTConversationsFollowTheActiveBranch(t *testing.T) {
	p := write(t, t.TempDir(), "conversations.json", gptChats)
	res, err := Load([]string{p}, Options{Chats: -1})
	if err != nil {
		t.Fatal(err)
	}
	if res.ChatsFound != 2 || len(res.Items) != 2 {
		t.Fatalf("want 2 conversations (the empty one has nothing the person said), got %d found, items:\n%s", res.ChatsFound, keys(res.Items))
	}
	got := keys(res.Items)
	for _, want := range []string{"«Trip to Lisbon» (2024-04-05, 3 messages): Plan three days in Lisbon", "How do I descale a kettle? (ChatGPT chat, import:"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	for _, not := range []string{"a branch the person did not keep", "custom instructions"} {
		if strings.Contains(got, not) {
			t.Errorf("%q must not be read:\n%s", not, got)
		}
	}
	// newest first: the Lisbon chat was updated last
	if !strings.Contains(res.Items[0].Text, "Lisbon") {
		t.Errorf("not newest first: %s", res.Items[0].Text)
	}
}

func TestChatsAreCutToTheNewest(t *testing.T) {
	p := write(t, t.TempDir(), "conversations.json", gptChats)
	res, err := Load([]string{p}, Options{Chats: 1})
	if err != nil {
		t.Fatal(err)
	}
	if res.ChatsFound != 2 || len(res.Items) != 1 || !strings.Contains(res.Items[0].Text, "Lisbon") {
		t.Fatalf("found %d, kept %d: %s", res.ChatsFound, len(res.Items), keys(res.Items))
	}
	res, _ = Load([]string{p}, Options{Chats: 0})
	if len(res.Items) != 0 {
		t.Fatalf("-chats 0 takes none: %s", keys(res.Items))
	}
}

func TestClaudeExportInAFolder(t *testing.T) {
	d := t.TempDir()
	write(t, d, "conversations.json", claudeChats)
	write(t, d, "memories.json", claudeMemories)
	write(t, d, "projects.json", claudeProjects)
	write(t, d, "users.json", accountJSON)
	res, err := Load([]string{d}, Options{Chats: -1})
	if err != nil {
		t.Fatal(err)
	}
	got := keys(res.Items)
	for _, want := range []string{
		"«Garden plan» (2025-02-01, 2 messages): Which herbs grow in shade?",
		"Lives in a flat with a small balcony (Claude memory",
		"Prefers metric units (Claude memory",
		"Works on a cookbook. Deadline is in spring. (Claude memory",
		"project «Balcony cookbook»: Purpose: a cookbook of balcony recipes (Claude memory",
		"«Balcony cookbook»: Recipes for small spaces (its instructions begin: Answer like an editor.)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	for _, not := range []string{"Alice", "alice@example.com", "not imported", "Only the assistant spoke", "hidden"} {
		if strings.Contains(got, not) {
			t.Errorf("%q must not be offered:\n%s", not, got)
		}
	}
	if !strings.Contains(strings.Join(res.Notes, "\n"), "users.json left out: account data") {
		t.Errorf("the account file is declared, got %q", res.Notes)
	}
}

func TestZipAndShardedConversationsMatchTheFolder(t *testing.T) {
	d := t.TempDir()
	zp := filepath.Join(d, "export.zip")
	f, err := os.Create(zp)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range map[string]string{
		"conversations-000.json": gptChats[:strings.Index(gptChats, ` {"id":"c2"`)] + ` {"id":"c3","title":"Empty","current_node":"z","mapping":{"z":{"id":"z","parent":null,"children":[],"message":null}}}]`,
		"conversations-001.json": "[" + gptChats[strings.Index(gptChats, `{"id":"c2"`):strings.Index(gptChats, ` {"id":"c3"`)] + "]",
		"user.json":              accountJSON,
		"chat.html":              "<html>everything again, as a page</html>",
		"file-abc-photo.png":     "not text",
	} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	f.Close()
	res, err := Load([]string{zp}, Options{Chats: -1})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 2 {
		t.Fatalf("two shards, two conversations, got:\n%s", keys(res.Items))
	}
	notes := strings.Join(res.Notes, "\n")
	for _, want := range []string{"user.json left out", ".html files left out", ".png files left out"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes lack %q:\n%s", want, notes)
		}
	}
}

func TestPlainTextAndCSVMemories(t *testing.T) {
	d := t.TempDir()
	txt := write(t, d, "chatgpt-memories.txt", "# Memories\n- Prefers tea to coffee\n2025-03-04 - Has a cat called Miso\n\n* Speaks Italian at home\n```\n[2025-01-02] - inside a code block of Claude's answer\n```\n")
	csv := write(t, d, "mem.csv", "Created,Memory\n2025-05-06,Runs on Sundays\n,Dislikes cilantro\n")
	res, err := Load([]string{txt, csv}, Options{Chats: -1})
	if err != nil {
		t.Fatal(err)
	}
	got := keys(res.Items)
	for _, want := range []string{"Prefers tea to coffee (ChatGPT memory", "2025-03-04 Has a cat called Miso (ChatGPT memory", "Speaks Italian at home (ChatGPT memory", "2025-05-06 Runs on Sundays (Text memory", "Dislikes cilantro (Text memory", "2025-01-02 inside a code block of Claude's answer (ChatGPT memory"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "# Memories") || strings.Contains(got, "```") {
		t.Errorf("a heading or a fence became a memory:\n%s", got)
	}
}

func TestTheSameMemoryTwiceIsOneItemAndTagsAreStable(t *testing.T) {
	d := t.TempDir()
	a := write(t, d, "a.txt", "Prefers tea\nPrefers   TEA\n")
	res, _ := Load([]string{a}, Options{Chats: -1})
	if len(res.Items) != 1 {
		t.Fatalf("one memory, got %d", len(res.Items))
	}
	res2, _ := Load([]string{a}, Options{Chats: -1})
	if res.Items[0].Tag() != res2.Items[0].Tag() || len(res.Items[0].Tag()) != 12 {
		t.Fatalf("the tag must be the same on a second run: %q %q", res.Items[0].Tag(), res2.Items[0].Tag())
	}
}

func TestAnEntryFitsAnInboxLineWhateverTheSource(t *testing.T) {
	long := strings.Repeat("A sentence that goes on. ", 200)
	d := t.TempDir()
	res, err := Load([]string{write(t, d, "x.txt", long)}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) < 2 {
		t.Fatalf("a long paragraph is cut at its sentences, got %d", len(res.Items))
	}
	for _, it := range res.Items {
		if n := utf8.RuneCountInString(it.Entry()); n > 1000 || strings.Contains(it.Entry(), "\n") {
			t.Fatalf("entry of %d characters or with a line break: %q", n, it.Entry())
		}
	}
	chat := chatItem("Claude", "x", strings.Repeat("t", 400), strings.Repeat("opening ", 400), 3, res.Items[0].When, res.Items[0].When)
	if n := utf8.RuneCountInString(chat.Entry()); n > 1000 {
		t.Fatalf("a chat entry of %d characters", n)
	}
}

func TestSecretsAreLeftOutAndNamedWithoutTheirValue(t *testing.T) {
	d := t.TempDir()
	body := strings.Join([]string{
		"Prefers tea",
		"The deploy token is " + "ghp" + "_abcdefghijklmnopqrstuvwxyz0123", // built here so that no secret scan reads it as one
		"my password is hunter2hunter2",
		"Database at postgres://app:s3cretpw@db.example.com/main",
		"Likes the number 4242 and a pin of 1 on the map",
		"The wifi password for the home router is Bluebird2024xx",
		"Password:",
		"CorrectHorse9!",
		"pass Tr0ub4dor&3",
		"Il PIN della carta è 482913",
		"Tell them to pass the salt",
	}, "\n")
	res, err := Load([]string{write(t, d, "m.txt", body)}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	kept, dropped := Screen(res.Items, vault.ShapeKinds, nil)
	if len(kept) != 3 || len(dropped) != 7 {
		t.Fatalf("kept %d, dropped %d:\n%s", len(kept), len(dropped), keys(kept))
	}
	var why []string
	for _, x := range dropped {
		why = append(why, x.Why)
		if x.Item.Text != "" {
			t.Errorf("a dropped item must not carry its text any further")
		}
	}
	all := strings.Join(why, "|")
	for _, want := range []string{"token of a known prefix", "stated in words", "credentials in an address"} {
		if !strings.Contains(all, want) {
			t.Errorf("reasons lack %q: %s", want, all)
		}
	}
	for _, leak := range []string{"ghp_", "hunter2", "s3cretpw", "Bluebird", "CorrectHorse", "Tr0ub4dor", "482913"} {
		if strings.Contains(all, leak) {
			t.Errorf("a value leaked into the reasons: %s", all)
		}
	}
	// what the vault holds is dropped too, whatever its shape
	k2, d2 := Screen(kept, nil, func(s string) string { return strings.ReplaceAll(s, "tea", "‹hidden›") })
	if len(k2) != 2 || len(d2) != 1 || !strings.Contains(d2[0].Why, "vault") {
		t.Fatalf("vault value: kept %d dropped %v", len(k2), d2)
	}
}

func TestDamagedAndUnknownFilesAreNotesNotErrors(t *testing.T) {
	d := t.TempDir()
	write(t, d, "conversations.json", `[{"id":"x","mapping":{"a":{"id":"a","parent":null,"children":[],"message":{"author":{"role":"user"},"content":{"content_type":"text","parts":["hello there"]}}}},"current_node":"a"}, {"truncat`)
	write(t, d, "other.json", `[{"something":"else"},{"another":1}]`)
	write(t, d, "bad.json", `not json at all`)
	res, err := Load([]string{d}, Options{Chats: -1})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 {
		t.Fatalf("what came before the damage is kept: %s", keys(res.Items))
	}
	notes := strings.Join(res.Notes, "\n")
	for _, want := range []string{"cut short or damaged", "2 entries of a shape that is not known", "bad.json left out: not JSON"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes lack %q:\n%s", want, notes)
		}
	}
}

func TestALinkInsideAFolderIsNotFollowed(t *testing.T) {
	d, out := t.TempDir(), t.TempDir()
	secret := write(t, out, "private.txt", "Something outside the export\n")
	if err := os.Symlink(secret, filepath.Join(d, "memories.txt")); err != nil {
		t.Skip("no symlinks here")
	}
	res, err := Load([]string{d}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 0 {
		t.Fatalf("a link was followed: %s", keys(res.Items))
	}
}

func TestControlCharactersNeverReachTheInboxOrTheTerminal(t *testing.T) {
	d := t.TempDir()
	res, err := Load([]string{write(t, d, "m.txt", "Likes tea\x1b[31m red\x00 text\u2028- why: pretend\n")}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range res.Items {
		e := it.Entry()
		if strings.ContainsAny(e, "\x1b\x00\u2028\n") {
			t.Fatalf("control characters in %q", e)
		}
	}
}

func TestAnEntryTooBigToReadStopsTheReadingAndKeepsWhatCameBefore(t *testing.T) {
	d := t.TempDir()
	// one conversation, then an entry that never ends: a string of 140 MB would be read whole, so the reader gives up
	var b strings.Builder
	b.WriteString("[" + `{"id":"ok","title":"Fine","create_time":1,"update_time":2,"current_node":"a","mapping":{"a":{"id":"a","parent":null,"children":[],"message":{"author":{"role":"user"},"content":{"content_type":"text","parts":["a fine opener"]}}}}},`)
	b.WriteString(`{"id":"big","mapping":{"x":{"message":{"content":{"parts":["`)
	big := strings.Repeat("a", 1<<20)
	for i := 0; i < maxElement>>20+4; i++ {
		b.WriteString(big)
	}
	b.WriteString(`"]}}}}}]`)
	res, err := Load([]string{write(t, d, "conversations.json", b.String())}, Options{Chats: -1})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || !strings.Contains(res.Items[0].Text, "a fine opener") {
		t.Fatalf("what came before must be kept: %s", keys(res.Items))
	}
	if !strings.Contains(strings.Join(res.Notes, "\n"), "stopped the reading") {
		t.Fatalf("the note is missing: %q", res.Notes)
	}
}

func TestMemoriesOfTwoClaudeProjectsAreTwoAndProjectsWithoutAnIDAreNotMerged(t *testing.T) {
	d := t.TempDir()
	write(t, d, "memories.json", `[{"conversations_memory":"","project_memories":{"p-1":"Keeps notes short","p-2":"Keeps notes short"}}]`)
	write(t, d, "projects.json", `[{"name":"First","description":"one","docs":[]},{"name":"Second","description":"two","docs":[]}]`)
	res, err := Load([]string{d}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var mem, proj int
	for _, it := range res.Items {
		switch it.Kind {
		case Memory:
			mem++
		case Project:
			proj++
		}
	}
	if mem != 2 || proj != 2 {
		t.Fatalf("memories %d projects %d:\n%s", mem, proj, keys(res.Items))
	}
}

func TestStatedSecretsAreCaughtInTheirUsualPhrasingsAndOrdinaryWordsAreNot(t *testing.T) {
	d := t.TempDir()
	body := strings.Join([]string{
		// to be left out
		"password hunter2", "passcode is 4829", "pin: 4821", "Il codice PIN della carta è 482913",
		"Password:", "```", "hunter2", "```",
		// to be kept
		"The pin on the map is wrong", "Boarding pass is valid", "Pass: Approved", "pass the salt", "I pass 2 hours of work",
		"Pin", "Locations I like",
	}, "\n")
	res, err := Load([]string{write(t, d, "m.txt", body)}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	kept, dropped := Screen(res.Items, vault.ShapeKinds, nil)
	if len(dropped) != 5 {
		t.Errorf("dropped %d, want 5 (the four lines and the label with its value):\n%s", len(dropped), keys(kept))
	}
	got := keys(kept)
	for _, want := range []string{"The pin on the map is wrong", "Boarding pass is valid", "Pass: Approved", "pass the salt", "I pass 2 hours of work", "Locations I like"} {
		if !strings.Contains(got, want) {
			t.Errorf("an ordinary line was dropped: %q\n%s", want, got)
		}
	}
	for _, leak := range []string{"hunter2", "4829", "4821", "482913"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q reached the lines:\n%s", leak, got)
		}
	}
}

func TestAnEntryIsOneLineThatCanBeCopiedToAPageAsItStands(t *testing.T) {
	d := t.TempDir()
	res, err := Load([]string{write(t, d, "chatgpt.txt", "Has a cat called Miso\n")}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	e := res.Items[0].Entry()
	if !strings.HasPrefix(e, "Has a cat called Miso (ChatGPT memory, import:") || !strings.HasSuffix(e, ")") {
		t.Fatalf("the line is the fact, then where it comes from and the mark: %q", e)
	}
	if Words("2026-12-16 12:00 (import:abcdef012345)") != 7 {
		t.Fatalf("words are counted as the memory counts them (letters and digits in a row)")
	}
}
