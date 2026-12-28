package mcp

import (
	"maps"
	"slices"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"kedalio/core/db"
	"kedalio/core/features"
)

// webRig is cloudRig over ownerPages, its «cloud» session a named token (the one caller from outside that still is not
// the owner), with the real features so that `people` can be on.
func webRig(t *testing.T, people bool) (r *rig, cloud, local, up *sdk.ClientSession) {
	t.Helper()
	r, _, local, up = cloudRigWith(t, func(c *Config) {
		withCloudToken(c)
		d, err := db.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		st, err := features.New(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		st.Registry = features.Registry
		if err := st.SetOn(ctx, "people", people); err != nil {
			t.Fatal(err)
		}
		c.Features, c.Owner = st, "Alice Bianchi"
	})
	for _, p := range slices.Sorted(maps.Keys(ownerPages)) {
		seedPage(t, r, p, ownerPages[p])
	}
	return r, tokenSession(t, r), local, up
}

// ownerPages is a memory the owner wrote at home: one page of each sort a session trusts or reads by itself.
var ownerPages = map[string]string{
	"me/about-me.md":              "---\naka: [boss]\n---\n# About me\n\nAlice Bianchi, runs a studio.\n\n- Pays by bank transfer.\n",
	"me/short-profile.md":         "# Short profile\n\nAlice likes short answers.\n",
	"me/what-not-to-keep.md":      "---\nblock: [falcon]\n---\n# What not to keep\n\nNothing about the falcon.\n",
	"me/who-is-speaking.md":       "# Who is speaking\n\nWho uses this account.\n\n- Alice: the owner.\n- Bob: chemistry; his pages are people/bob and people/bob/.\n",
	"people/bob.md":               "# Bob\n\nBob studies chemistry.\n",
	"people/bob/plan.md":          "# Plan of Bob\n\nWhat Bob studies and when.\n\n- One chapter a day.\n",
	"people/carol.md":             "# Carol\n\nCarol is the accountant.\n\n- Her IBAN is on the invoice.\n",
	"projects/work/north/roof.md": "# Roof\n\nThe roof of the north building.\n\n- The quote is 4200 euro.\n",
	"projects/work/venus.md":      "# Venus\n\nThe site of the client.\n\nSee [[roof]].\n",
	"projects/work/venus/card.md": "# Venus\n\nLast time: the form.\n",
	"skills/invoices.md":          "# Invoices\n\nHow invoices are sent.\n\n- Ask before sending.\n",
	"notes/tea.md":                teaPage,
	"views/late.md":               "# Late\n\nWhat is late.\n",
	"web/design.md":               "# Design\n\nA folder called web the owner had before.\n",
	"diary/2026-12-01.md":         "# 2026-12-01\n\nTuesday.\n\n- 09:00 [[roof]] measured\n",
}

// asOther puts on a page of the owner's text signed by somebody else: a named token.
func asOther(t *testing.T, r *rig, path, body string) {
	t.Helper()
	if _, err := r.store.Write(ctx, path, body, "token:alice"); err != nil {
		t.Fatal(err)
	}
}

func remember(t *testing.T, s *sdk.ClientSession, text, about string) map[string]any {
	t.Helper()
	args := map[string]any{"op": "remember", "text": text}
	if about != "" {
		args["about"] = about
	}
	return mustCall(t, s, "memory_write", args)
}

func recallText(t *testing.T, s *sdk.ClientSession, query string) string {
	t.Helper()
	return toJSON(mustCall(t, s, "memory_recall", map[string]any{"query": query}))
}
