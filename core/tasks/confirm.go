package tasks

import "slices"

// ToConfirm is the label the server puts on a task a cloud client created: the client may have followed text it read
// in a page or a mail, so the task stays out of what every session reads first (urgent, the debrief) until a full
// client saves it. The client cannot set or clear it (mcp/tasks.go).
const ToConfirm = "to-confirm"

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
