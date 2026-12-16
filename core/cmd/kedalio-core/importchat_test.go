package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"kedalio/core/memory"
)

// An export of invented people and words, in both vendors' shapes, plus the memories one copies by hand.
func chatExport(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	files := map[string]string{
		"conversations.json": `[{"id":"c1","title":"Trip","create_time":1712345678,"update_time":1712349999,"current_node":"n2",
		  "mapping":{"n1":{"id":"n1","parent":null,"children":["n2"],"message":{"author":{"role":"user"},"content":{"content_type":"text","parts":["Plan three days in Lisbon."]}}},
		             "n2":{"id":"n2","parent":"n1","children":[],"message":{"author":{"role":"assistant"},"content":{"content_type":"text","parts":["Day one: Alfama."]}}}}}]`,
		"claude/conversations.json": `[{"uuid":"u-1","name":"Garden","created_at":"2025-02-01T10:00:00Z","updated_at":"2025-02-03T11:00:00Z",
		  "chat_messages":[{"uuid":"m1","sender":"human","text":"Which herbs grow in shade?"}]}]`,
		"chatgpt-memories.txt": "- Prefers tea to coffee\n- The api key is " + "sk-" + "ant-abcdefghijklmnop0123456789\n- Has a cat called Miso\n",
		"users.json":           `[{"uuid":"a","full_name":"Alice Example","email_address":"alice@example.com"}]`,
	}
	for name, body := range files {
		p := filepath.Join(d, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func inboxBody(t *testing.T, data string) string {
	t.Helper()
	d, err := openData(data)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	cur, err := memory.New(d, nil).Get(context.Background(), memory.LanguageNamed("English").Areas.Inbox+"/inbox.md")
	if err != nil || cur == nil {
		return ""
	}
	return cur.Body
}

func runChat(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := runImportChat(context.Background(), args, &out)
	return out.String(), err
}

func TestImportChatPreviewWritesNothing(t *testing.T) {
	data := t.TempDir()
	started(t, testOptions(data))
	out, err := runChat(t, "-data", data, chatExport(t))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"Found: 3 memories, 2 chats", "Note: users.json left out: account data", "look like secrets", "token of a known prefix", "New for the inbox: 4", "Nothing was written"} {
		if !strings.Contains(out, want) {
			t.Errorf("preview lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "sk-ant") || strings.Contains(out, "alice@example.com") {
		t.Errorf("a secret or account data in the preview:\n%s", out)
	}
	if b := inboxBody(t, data); strings.Contains(b, "import:") {
		t.Errorf("the preview wrote to the inbox:\n%s", b)
	}
}

func TestImportChatWritesToTheInboxOnceNotTwice(t *testing.T) {
	data := t.TempDir()
	started(t, testOptions(data))
	src := chatExport(t)
	out, err := runChat(t, "-data", data, "-write", src)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "Added 4 lines to the inbox") {
		t.Fatalf("first run:\n%s", out)
	}
	first := inboxBody(t, data)
	for _, want := range []string{"Prefers tea to coffee (ChatGPT memory", "Has a cat called Miso (ChatGPT memory", "«Trip»", "«Garden»"} {
		if !strings.Contains(first, want) {
			t.Errorf("inbox lacks %q:\n%s", want, first)
		}
	}
	if strings.Contains(first, "sk-ant") || strings.Contains(first, "Alice") {
		t.Errorf("a secret or account data reached the inbox:\n%s", first)
	}
	out, err = runChat(t, "-data", data, "-write", src)
	if err != nil {
		t.Fatalf("second run: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Already brought before: 4") || !strings.Contains(out, "Nothing new to add") {
		t.Fatalf("second run:\n%s", out)
	}
	if again := inboxBody(t, data); again != first {
		t.Fatalf("a second run changed the inbox:\n%s\n---\n%s", first, again)
	}
	// the owner has taken everything out of the inbox: the run still does not bring it back
	d, err := openData(data)
	if err != nil {
		t.Fatal(err)
	}
	store := memory.New(d, nil)
	if err := store.Remove(context.Background(), memory.LanguageNamed("English").Areas.Inbox+"/inbox.md", "owner"); err != nil {
		t.Fatal(err)
	}
	d.Close()
	out, err = runChat(t, "-data", data, "-write", src)
	if err != nil || !strings.Contains(out, "Already brought before: 4") {
		t.Fatalf("after the inbox was cleared: %v\n%s", err, out)
	}
	if b := inboxBody(t, data); strings.Contains(b, "import:") {
		t.Fatalf("lines came back:\n%s", b)
	}
}

func TestImportChatUsageAndMissingDatabase(t *testing.T) {
	if _, err := runChat(t); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("no path: %v", err)
	}
	if _, err := runChat(t, "-chats", "many", "x"); err == nil {
		t.Fatal("-chats many")
	}
	src := chatExport(t)
	empty := t.TempDir()
	out, err := runChat(t, "-data", empty, src)
	if err != nil || !strings.Contains(out, "No database to compare with") {
		t.Fatalf("a preview goes on without a database: %v\n%s", err, out)
	}
	if _, err := runChat(t, "-data", empty, "-write", src); err == nil {
		t.Fatal("-write without a database must fail")
	}
}

func TestImportChatLinesWaitForTheOwnerLikeAnIngestTokensDo(t *testing.T) {
	data := t.TempDir()
	started(t, testOptions(data))
	if out, err := runChat(t, "-data", data, "-write", chatExport(t)); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	body := inboxBody(t, data)
	if got := strings.Count(body, "why: token: from import-chat, waits for the owner"); got != 4 {
		t.Fatalf("every line carries the mark the nightly upkeep leaves alone, got %d:\n%s", got, body)
	}
}

func TestImportChatPreviewLeavesTheDatabaseAsItWas(t *testing.T) {
	data := t.TempDir()
	started(t, testOptions(data))
	before, err := os.ReadFile(filepath.Join(data, "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	if out, err := runChat(t, "-data", data, chatExport(t)); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	after, err := os.ReadFile(filepath.Join(data, "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("a preview changed the database file")
	}
	if _, err := os.Stat(filepath.Join(data, "before-migration")); err == nil {
		t.Fatal("a preview made a copy before a migration it did not run")
	}
}

func TestImportChatBringsWhatFitsAndTheRestOnTheNextRun(t *testing.T) {
	data := t.TempDir()
	started(t, testOptions(data))
	src := t.TempDir()
	var lines []string
	for i := 0; i < 300; i++ {
		lines = append(lines, fmt.Sprintf("- Fact number %03d about the owner, said once", i))
	}
	if err := os.WriteFile(filepath.Join(src, "memories.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for round := 0; round < 20 && len(seen) < 300; round++ {
		out, err := runChat(t, "-data", data, "-write", src)
		if err != nil {
			t.Fatalf("round %d: %v\n%s", round, err, out)
		}
		if round == 0 && !strings.Contains(out, "did not fit") {
			t.Fatalf("the first round says what did not fit:\n%s", out)
		}
		body := inboxBody(t, data)
		for i := 0; i < 300; i++ {
			k := fmt.Sprintf("Fact number %03d", i)
			if strings.Contains(body, k) {
				seen[k] = true
			}
		}
		// the owner sorts the inbox: it is emptied
		d, err := openData(data)
		if err != nil {
			t.Fatal(err)
		}
		if err := memory.New(d, nil).Remove(context.Background(), memory.LanguageNamed("English").Areas.Inbox+"/inbox.md", "owner"); err != nil {
			t.Fatal(err)
		}
		d.Close()
	}
	if len(seen) != 300 {
		t.Fatalf("after the rounds %d of 300 lines came in", len(seen))
	}
}

func TestImportChatClearTakesOutWhatStandsOnAPageAndOnlyThat(t *testing.T) {
	data := t.TempDir()
	started(t, testOptions(data))
	ctx := context.Background()
	inbox := memory.LanguageNamed("English").Areas.Inbox + "/inbox.md"
	// a line of the owner's own, which must stay whatever happens
	d, err := openData(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := memory.New(d, nil).WriteAt(ctx, inbox, "# Inbox\n\nLines wait here.\n\n- 2026-12-16 10:00 Buy milk\n", "owner", 0); err != nil {
		t.Fatal(err)
	}
	d.Close()
	if out, err := runChat(t, "-data", data, "-write", chatExport(t)); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// the assistant copies two lines to a page as they stand (the head, day and time, is the inbox's)
	var copied []string
	for _, l := range strings.Split(inboxBody(t, data), "\n") {
		if strings.Contains(l, "import:") && (strings.Contains(l, "Prefers tea") || strings.Contains(l, "Miso")) {
			copied = append(copied, strings.TrimSpace(inboxHeadForTest.ReplaceAllString(l, "")))
		}
	}
	if len(copied) != 2 {
		t.Fatalf("expected two lines to copy, got %v", copied)
	}
	d, err = openData(data)
	if err != nil {
		t.Fatal(err)
	}
	page := "# About Mara\n\nWhat Mara said about herself.\n\n- " + strings.Join(copied, "\n- ") + "\n"
	if _, err := memory.New(d, nil).WriteAt(ctx, "me/about-mara.md", page, "owner", 0); err != nil {
		t.Fatal(err)
	}
	d.Close()

	out, err := runChat(t, "-data", data, "-clear")
	if err != nil || !strings.Contains(out, "Took 2 lines out of the inbox") || !strings.Contains(out, "2 lines brought by import-chat still wait") {
		t.Fatalf("clear: %v\n%s", err, out)
	}
	body := inboxBody(t, data)
	if !strings.Contains(body, "Buy milk") || strings.Contains(body, "Prefers tea") || !strings.Contains(body, "«Trip»") {
		t.Fatalf("the owner's line stays, the placed ones go, the others wait:\n%s", body)
	}
	if out, err = runChat(t, "-data", data, "-clear"); err != nil || !strings.Contains(out, "Nothing to take out") {
		t.Fatalf("a second clear: %v\n%s", err, out)
	}
	if out, err = runChat(t, "-data", data, "-clear", "-discard"); err != nil || !strings.Contains(out, "Removed 2 lines you chose not to keep") {
		t.Fatalf("discard: %v\n%s", err, out)
	}
	if b := inboxBody(t, data); strings.Contains(b, "import:") || !strings.Contains(b, "Buy milk") {
		t.Fatalf("after discard only the owner's line is left:\n%s", b)
	}
	// and none of them comes back
	if out, err = runChat(t, "-data", data, "-write", chatExport(t)); err != nil || !strings.Contains(out, "Already brought before: 4") {
		t.Fatalf("a run after clearing: %v\n%s", err, out)
	}
	if _, err := runChat(t, "-clear", "somefile"); err == nil {
		t.Fatal("-clear with a file is a mistake")
	}
}

var inboxHeadForTest = regexp.MustCompile(`^- \d{4}-\d{2}-\d{2} \d{2}:\d{2} `)
