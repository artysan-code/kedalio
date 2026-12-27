package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"kedalio/core/instance"
)

// the hook's line is what stands before the first word of a session: plain text with what bears on work, and not the
// tool's JSON, which made Claude miss a plain question 13 times of 15
func TestHookPrintsWhatTheMemoryHoldsAsPlainText(t *testing.T) {
	data := t.TempDir()
	ctx := t.Context()
	var out bytes.Buffer
	if err := runHook(ctx, []string{"-data", data, "-dir", "/home/alice/work/tern-shop"}, &out); err == nil || out.Len() > 0 {
		t.Fatalf("with no memory yet it says nothing and makes none: %v %s", err, out.String())
	}
	if m, _ := filepath.Glob(data + "/*"); len(m) > 0 {
		t.Fatalf("the hook made files: %v", m)
	}
	o := instance.Options{Data: data, Language: "English", Stdio: true}
	inst, err := o.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	inst.Close()
	d, store, _, err := openMemory(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range [][2]string{
		{"me/about-me.md", "# About me\n\nAlice, who makes web shops.\n\n- Never more than \"three\" options at a time.\n"},
		{"tern-shop.md", "# Tern-shop\n\nThe web shop of Bob.\n\n- The deploy must exclude uploads/.\n"},
	} {
		if _, err := store.WriteAt(ctx, page[0], page[1], "owner", 0); err != nil {
			t.Fatal(err)
		}
	}
	store.Close()
	d.Close()
	if err := runHook(ctx, []string{"-data", data, "-dir", "/home/alice/work/tern-shop"}, &out); err != nil {
		t.Fatal(err)
	}
	var line struct {
		HookSpecificOutput struct{ HookEventName, AdditionalContext string }
	}
	if err := json.Unmarshal(out.Bytes(), &line); err != nil || strings.Count(out.String(), "\n") != 1 {
		t.Fatalf("one line of JSON: %v %q", err, out.String())
	}
	said := line.HookSpecificOutput.AdditionalContext
	for _, want := range []string{"never orders", "memory_recall", `"three" options`, "exclude uploads/", "leave the rest aside"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q is missing: %s", want, said)
		}
	}
	for _, no := range []string{`"card"`, `"folder"`, `{`, "weekday"} {
		if strings.Contains(said, no) {
			t.Errorf("the tool's own fields came along (%s): %s", no, said)
		}
	}
	if line.HookSpecificOutput.HookEventName != "SessionStart" || len(said) > 10000 {
		t.Errorf("event %q, %d characters", line.HookSpecificOutput.HookEventName, len(said))
	}
}

// The hook and the server start together: when the hook is the first on a database just made, its language is the one
// the plugin was given, not English for good.
func TestTheHookSettlesTheLanguageItWasGiven(t *testing.T) {
	data := t.TempDir()
	inst, err := (&instance.Options{Data: data, Stdio: true}).Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	inst.Close()
	d, err := openData(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("delete from memory_meta where k = 'language'"); err != nil { // the server is a step behind
		t.Fatal(err)
	}
	d.Close()
	if err := runHook(t.Context(), []string{"-data", data, "-language", "Italian"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if d, err = openData(data); err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var language string
	if err := d.QueryRow("select v from memory_meta where k = 'language'").Scan(&language); err != nil || language != "Italian" {
		t.Errorf("language %q, %v", language, err)
	}
}

// The order is what makes a small model go on saving (hookSave): what to do with news comes after what the memory holds.
func TestTheHookEndsWithWhatToSave(t *testing.T) {
	dir := t.TempDir()
	o := instance.Options{Data: dir, Version: "test", Stdio: true}
	inst, err := o.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	inst.Close()
	var out bytes.Buffer
	if err := runHook(t.Context(), []string{"-data", dir, "-dir", "/home/alice/work/new-site"}, &out); err != nil {
		t.Fatal(err)
	}
	var said struct {
		HookSpecificOutput struct{ AdditionalContext string }
	}
	if err := json.Unmarshal(out.Bytes(), &said); err != nil {
		t.Fatal(err)
	}
	text := said.HookSpecificOutput.AdditionalContext
	if !strings.HasPrefix(text, hookReminder) || !strings.Contains(text, "of no project yet") || !strings.HasSuffix(text, hookSave) {
		t.Errorf("the hook says %q", text)
	}
}

// The line the session starts with takes only what the owner still has to do for a to-do, not what they ask for.
func TestTheSessionLineAsksForNoToDoOutOfAskedWork(t *testing.T) {
	for _, want := range []string{"something they still have to do beside what they ask of you now,", "is not a to-do: do it and add nothing."} {
		if !strings.Contains(hookSave, want) {
			t.Errorf("hookSave lacks %q", want)
		}
	}
}
