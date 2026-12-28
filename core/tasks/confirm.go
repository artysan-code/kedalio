package tasks

import "slices"

// ToConfirm is the label the server puts on a task a named token created: the program may have followed text it read
// in a page or a mail, so the task stays out of what every session reads first (urgent, the debrief) until a client at
// full saves it. A token cannot set or clear it (mcp/tasks.go).
const ToConfirm = "to-confirm"

// WebWords is the label of a task whose words, those a line of a list shows, are a named token's (or a web chat's, under
// 1.15.0 and before), until a client at full writes its title.
const WebWords = "web-words"

// WebTouched is the server's mark on a task of the owner's that a cloud client changed without choosing a word of its line
// (a log, a step): it stays in the lists, with a sign, or anyone could take a task out of them with a note.
const WebTouched = "web-touched"

// HasWebWords is whether the words of the task's line are, or may be, a cloud client's.
func HasWebWords(t Task) bool {
	return slices.Contains(t.Labels, WebWords) || NeedsConfirm(t)
}

// NeedsConfirm is whether the task waits for the owner.
func NeedsConfirm(t Task) bool { return slices.Contains(t.Labels, ToConfirm) }

// Confirmed is the tasks without the ones that wait for the owner.
func Confirmed(all []Task) []Task {
	out := make([]Task, 0, len(all))
	for _, t := range all {
		if !NeedsConfirm(t) {
			out = append(out, t)
		}
	}
	return out
}
