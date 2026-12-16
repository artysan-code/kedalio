package mcp

import (
	"slices"
	"strings"

	"kedalio/core/frontmatter"
	"kedalio/core/memory"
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
		names := frontmatter.Aka(body)
		for i := range names {
			names[i] = strings.ToLower(names[i])
		}
		slices.Sort(names)
		return strings.Join(names, "\n")
	}
	return frontmatter.Fields(body)[key]
}

// keptKeys refuses an upkeep write that removes or changes one of upkeepKeys of a page. after is "" for a page the upkeep
// deletes (a merge). A line the page no longer holds must be held as it is by a page the text moved to (kept): a merged
// page rewritten as a pointer loses nothing when the page that keeps its text carries the line.
func keptKeys(before, after string, kept []string) error {
	var lost []string
	for _, k := range upkeepKeys {
		was := keyValue(before, k)
		if was == "" {
			continue
		}
		if after != "" && keyValue(after, k) == was {
			continue
		}
		if !slices.ContainsFunc(kept, func(b string) bool { return keyValue(b, k) == was }) {
			lost = append(lost, k)
		}
	}
	if len(lost) == 0 {
		return nil
	}
	fix := "keep the line in this page's front matter as it is, or put it as it is in the front matter of the page that keeps the text and name that page in kept_in"
	return refusal("front matter", strings.Join(lost, ", ")+" would be removed or changed: the upkeep leaves them to the owner", fix)
}
