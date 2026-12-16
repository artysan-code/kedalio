package mcp

import (
	"slices"
	"strings"

	"kedalio/core/frontmatter"
	"kedalio/core/memory"
	"kedalio/core/upkeep"
)

// factDays refuses a write that brings or changes `checked` or `until` to something that is not a real day. Only what the
// write changes counts: a page that holds a malformed value from before stays editable, as with a secret.
func factDays(was, body string) error {
	bad := memory.BadFactDays(was, body)
	var issues []issue
	for _, k := range memory.FactDayKeys {
		if v, in := bad[k]; in {
			issues = append(issues, issue{k, "\"" + v + "\" is not a day that exists",
				"write " + k + " as YYYY-MM-DD, a real day (2026-11-30), or take the line out"})
		}
	}
	if len(issues) == 0 {
		return nil
	}
	return &callError{issues}
}

// upkeepKeys are the front matter lines the upkeep never removes or changes: they say where a page comes from, how far it
// holds, what it is also called and that it was replaced, and none of that is in the sentences it checks.
var upkeepKeys = []string{memory.KeyOrigin, memory.KeyChecked, memory.KeyUntil, "aka", "status"}

// keyValue is what a page's front matter holds under key, as one comparable string; "" when it has none. The aka names are
// compared as a set.
func keyValue(body, key string) string {
	if key == "aka" {
		names := frontmatter.AkaAll(body)
		for i := range names {
			names[i] = strings.ToLower(names[i])
		}
		slices.Sort(names)
		return strings.Join(names, "\n")
	}
	return frontmatter.Fields(body)[key]
}

// ownerKeys are the lines only the owner sets: when something stops being true, or is replaced, is theirs to say.
var ownerKeys = map[string]bool{memory.KeyUntil: true, "status": true}

// receivers are the pages of kept that took text of this write: one holds a sentence or line that before has and after
// lacks. A page that merely holds the same `checked` or `status` is not the one that keeps the text.
func receivers(before, after string, kept []string) []string {
	all := len(upkeep.Lost(before, after, nil))
	var out []string
	for _, b := range kept {
		if len(upkeep.Lost(before, after, []string{b})) < all {
			out = append(out, b)
		}
	}
	return out
}

// keptKeys refuses an upkeep write that adds, removes or changes one of upkeepKeys of a page. after is "" for a page the
// upkeep deletes (a merge). A line the page no longer holds must be held as it is by a page that took its text (kept):
// a merged page rewritten as a pointer loses nothing when the page that keeps its text carries the line. `until` and
// `status` are the owner's: the upkeep never adds one or changes it.
func keptKeys(before, after string, kept []string) error {
	var lost []string
	var to []string
	got := false
	for _, k := range upkeepKeys {
		was := keyValue(before, k)
		if after != "" && ownerKeys[k] && keyValue(after, k) != "" && keyValue(after, k) != was {
			lost = append(lost, k)
			continue
		}
		if was == "" || (after != "" && keyValue(after, k) == was) {
			continue
		}
		if !got {
			to, got = receivers(before, after, kept), true
		}
		if !slices.ContainsFunc(to, func(b string) bool { return keyValue(b, k) == was }) {
			lost = append(lost, k)
		}
	}
	if len(lost) == 0 {
		return nil
	}
	fix := "keep the line in this page's front matter as it is, or put it as it is in the front matter of the page that takes this page's text and name that page in kept_in; `until` and `status` are the owner's to add or change"
	return refusal("front matter", strings.Join(lost, ", ")+" would be added, removed or changed: the upkeep leaves them to the owner", fix)
}
