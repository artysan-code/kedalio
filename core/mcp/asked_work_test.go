package mcp

import (
	"strings"
	"testing"
)

// What the owner asks the assistant to write or work out is not a to-do of theirs: models added one. These sentences
// are the ones measured together, on the instructions and on the tool: with «an appointment» among the things not to add
// in the tool too, a small model left out four in nine told on purpose; with it named as a to-do in both, others came back.
func TestWhatIsAskedOfTheAssistantIsNoToDo(t *testing.T) {
	r := newRig(t, nil)
	said := r.srv.instructionsFor(nil)
	for _, want := range []string{"what they say they still have to do (tasks_save).", "A thing they say they still have to do, beside what they ask of you: tasks_save,",
		"An appointment, a plan, a list or a message they ask you to write or work out is not one: do it and add nothing. What they ask you to note is."} {
		if !strings.Contains(said, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	for _, tool := range r.srv.taskTools() {
		if tool.name != "tasks_save" {
			continue
		}
		for _, want := range []string{"The user says they still have something to do, beside what they ask of you now: add it",
			"A plan, a list or a message they ask you to write or work out is not one: do it and add nothing. What they ask you to note or remember is one, an appointment too."} {
			if !strings.Contains(tool.description, want) {
				t.Errorf("tasks_save lacks %q: %s", want, tool.description)
			}
		}
		return
	}
	t.Fatal("no tasks_save")
}
