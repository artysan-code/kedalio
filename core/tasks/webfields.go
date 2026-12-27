package tasks

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"kedalio/core/memory"
	"kedalio/protocol"
)

// The fields of a task's line that are no free text take no words of a chat on the web: only what the memory already
// has, so there is nothing to mark.

var webRefRe = regexp.MustCompile(`^[A-Za-z0-9.-]{0,19}[0-9][A-Za-z0-9.-]{0,19}$`)

// NewToTheMemory is the first of those fields of q that holds something the memory does not have, "" for none. The
// project is the caller's to judge.
func (b *Book) NewToTheMemory(ctx context.Context, q protocol.TasksSave) (string, error) {
	if q.Ref != nil {
		if r := strings.TrimSpace(*q.Ref); r != "" && (len(r) > 20 || !webRefRe.MatchString(r)) {
			return "ref", nil
		}
	}
	all, err := b.List(ctx)
	if err != nil {
		return "", err
	}
	docs, err := b.Store.List(ctx, "", memory.ListOpts{Limit: 100000})
	if err != nil {
		return "", err
	}
	person, err := b.peopleResolver(ctx)
	if err != nil {
		return "", err
	}
	ids, stages, labels, pages := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	used := map[string]map[string]bool{"for": {}, "assigned_to": {}, "waiting_on": {}}
	for _, t := range all {
		ids[t.ID] = true
		stages[t.Stage] = true
		for _, l := range t.Labels {
			labels[strings.ToLower(l)] = true
		}
		for _, r := range RelsOf(t) {
			if of := used[r.Rel]; of != nil {
				of[strings.ToLower(r.Target)] = true
				of[nameKey(r.Target)] = true
			}
		}
	}
	// the web's own pages are named by the web: they are no page of the memory here
	for _, d := range docs {
		if path := strings.ToLower(strings.TrimSuffix(d.Path, ".md")); !strings.HasPrefix(path, "web/") {
			pages[path] = true
			pages[lastPart(path)] = true
		}
	}
	// name is compared whole: what stands before a slash or around the link would be words of its own
	name := func(v string) string {
		v = strings.TrimSpace(v)
		if inner, ok := strings.CutPrefix(v, "[["); ok {
			v = strings.TrimSuffix(inner, "]]")
		}
		return strings.ToLower(strings.TrimSpace(strings.TrimSuffix(v, ".md")))
	}
	resolves := func(v string) bool {
		n := name(v)
		return ids[strings.TrimPrefix(n, "#")] || pages[n] || isMe(n, b.Me) && !strings.Contains(n, "/") ||
			!strings.ContainsAny(n, "/|#\n") && person(n) != ""
	}
	for _, f := range []struct {
		field string
		value *string
	}{{"for", q.For}, {"assigned_to", q.AssignedTo}, {"waiting_on", q.WaitingOn}} {
		if f.value == nil || strings.TrimSpace(*f.value) == "" {
			continue
		}
		v := strings.TrimSpace(*f.value)
		if !ValidDay(v) && !resolves(v) && !used[f.field][name(v)] {
			return f.field, nil
		}
	}
	if q.Stage != nil {
		if s := strings.ToLower(strings.Join(strings.Fields(*q.Stage), " ")); s != "" && !stages[s] {
			return "stage", nil
		}
	}
	if q.Labels != nil {
		for _, l := range words(*q.Labels, true) {
			if !labels[l] && !slices.Contains([]string{ToConfirm, WebWords, WebTouched}, l) {
				return "labels", nil
			}
		}
	}
	for _, f := range []struct {
		field  string
		values *[]string
	}{{"about", q.About}, {"related", q.Related}} {
		if f.values == nil {
			continue
		}
		for _, v := range *f.values {
			if strings.TrimSpace(v) != "" && !resolves(v) {
				return f.field, nil
			}
		}
	}
	return "", nil
}
