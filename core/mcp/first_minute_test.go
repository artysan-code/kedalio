package mcp

import (
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// heard is what a plain recall gives back, as a page or as something waiting in the inbox.
func heard(t *testing.T, s *sdk.ClientSession, query, want string) (page bool, waiting map[string]any) {
	t.Helper()
	out := mustCall(t, s, "memory_recall", map[string]any{"query": query})
	for _, p := range out["pages"].([]any) {
		if strings.Contains(p.(map[string]any)["body"].(string), want) {
			return true, nil
		}
	}
	list, _ := out["waiting"].([]any)
	for _, w := range list {
		if strings.Contains(w.(map[string]any)["text"].(string), want) {
			return false, w.(map[string]any)
		}
	}
	t.Fatalf("recall %q does not give %q back: %v", query, want, out)
	return false, nil
}

// The first minute of a new memory: what one assistant is told, a second one finds with a plain recall.
func TestFirstMinute(t *testing.T) {
	_, cloud, local, _ := cloudRig(t)
	remember := func(s *sdk.ClientSession, text, about string) {
		t.Helper()
		args := map[string]any{"op": "remember", "text": text}
		if about != "" {
			args["about"] = about
		}
		mustCall(t, s, "memory_write", args)
	}
	remember(local, "I prefer short answers.", "me")
	if page, _ := heard(t, cloud, "short answers", "I prefer short answers."); !page {
		t.Error("the fact about the owner is not on a page")
	}
	remember(local, "Bob is allergic to walnuts.", "Bob")
	heard(t, cloud, "is Bob allergic to anything?", "allergic to walnuts")
	remember(local, "The spare key lives under the blue flowerpot.", "")
	if page, w := heard(t, cloud, "where is the spare key", "blue flowerpot"); page || w["from"] != nil || w["day"] == "" {
		t.Errorf("a fact with no about: page %v, %v", page, w)
	}
	remember(cloud, "The boiler is serviced in October.", "me")
	if page, w := heard(t, local, "boiler serviced", "serviced in October"); page || w["from"] != "Claude" {
		t.Errorf("a cloud client's fact: page %v, %v", page, w)
	}
}

func TestFirstMinuteInEveryLanguage(t *testing.T) {
	for _, lang := range []string{"English", "Italian", "Spanish", "French", "German", "Portuguese"} {
		t.Run(lang, func(t *testing.T) {
			r := aliceBianchiRig(t, lang)
			mustCall(t, r.session(t), "memory_write", map[string]any{"op": "remember", "text": "I prefer short answers.", "about": "me"})
			if page, _ := heard(t, r.session(t), "short answers", "I prefer short answers."); !page {
				t.Error("not on a page")
			}
		})
	}
}
