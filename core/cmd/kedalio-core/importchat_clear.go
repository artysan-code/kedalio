package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"kedalio/core/memory"
)

// importMark closes the line of an inbox entry that import-chat wrote: «… (ChatGPT memory, import:090d248d86eb)».
var importMark = regexp.MustCompile(`import:([0-9a-f]{12})\)\s*$`)

// inboxHead is the day and time the inbox puts before the first line of an entry.
var inboxHead = regexp.MustCompile(`^- \d{4}-\d{2}-\d{2} \d{2}:\d{2} `)

func squash(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// clearInbox is `import-chat -clear`: it takes out of the inbox the lines this command brought and that now stand on a
// page, as the person's assistant copied them, so that the inbox has room again. A line is given up only when its
// whole text is found on a page that is not the inbox, a diary day or a task (the check inbox_placed makes, which the
// upkeep's worklist does not offer for lines that wait for the owner). With discard it also takes out the ones the person
// chose not to keep: they were brought once and are remembered as brought, so they do not come back. A line that is not
// ours is never touched.
func clearInbox(ctx context.Context, w *chatImporter, discard bool, out io.Writer) error {
	cur, err := w.store.Get(ctx, w.inbox)
	if err != nil {
		return err
	}
	if cur == nil {
		fmt.Fprintln(out, "The inbox is empty: nothing to clear.")
		return nil
	}
	infos, err := w.store.List(ctx, "", memory.ListOpts{Limit: 100000})
	if err != nil {
		return err
	}
	var hay []string
	for _, in := range infos {
		if in.Path == w.inbox || strings.HasPrefix(in.Path, w.areas.Diary+"/") || strings.HasPrefix(in.Path, "views/") {
			continue
		}
		d, err := w.store.Get(ctx, in.Path)
		if err != nil {
			return err
		}
		if d != nil {
			hay = append(hay, squash(d.Body))
		}
	}
	onAPage := func(text string) bool {
		t := squash(text)
		for _, h := range hay {
			if strings.Contains(h, t) {
				return true
			}
		}
		return false
	}

	lines := strings.Split(cur.Body, "\n")
	var keep []string
	placed, dropped, waiting := 0, 0, 0
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if !strings.HasPrefix(l, "- ") {
			keep = append(keep, l)
			continue
		}
		// one entry: its first line and the indented lines under it
		j := i + 1
		for j < len(lines) && strings.HasPrefix(lines[j], " ") && strings.TrimSpace(lines[j]) != "" {
			j++
		}
		entry := lines[i:j]
		i = j - 1
		if !importMark.MatchString(entry[0]) {
			keep = append(keep, entry...)
			continue
		}
		switch {
		case onAPage(inboxHead.ReplaceAllString(entry[0], "")):
			placed++
		case discard:
			dropped++
		default:
			waiting++
			keep = append(keep, entry...)
		}
	}
	if placed+dropped == 0 {
		fmt.Fprintf(out, "Nothing to take out. %d lines brought by import-chat wait in the inbox: copy the ones worth keeping to pages, as they stand, or use -clear -discard for the rest.\n", waiting)
		return nil
	}
	if _, err := w.store.WriteAt(ctx, w.inbox, strings.Join(keep, "\n"), "import-chat", cur.Rev); err != nil {
		return fmt.Errorf("the inbox changed while it was being cleared: run it again (%w)", err)
	}
	switch {
	case placed > 0 && dropped > 0:
		fmt.Fprintf(out, "Took %d lines out of the inbox because they stand on pages now, and %d you chose not to keep.", placed, dropped)
	case placed > 0:
		fmt.Fprintf(out, "Took %d lines out of the inbox because they stand on pages now.", placed)
	default:
		fmt.Fprintf(out, "Removed %d lines you chose not to keep.", dropped)
	}
	fmt.Fprintf(out, " %d lines brought by import-chat still wait there.\n", waiting)
	return nil
}

var errNoClearPaths = errors.New("-clear works on the inbox and takes no files, -write, -chats or -source")
