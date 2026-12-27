package mcp

import (
	"strings"
	"testing"
)

// What the owner asks the assistant to write or work out is not a to-do of theirs: models added one. These sentences
// are the ones measured, on the instructions and on the tool alike, as one place alone did not hold. An appointment is
// named as a to-do: while it stood among the things not to add, a small model left out four in nine told on purpose.
func TestWhatIsAskedOfTheAssistantIsNoToDo(t *testing.T) {
	r := newRig(t, nil)
	said := r.srv.instructionsFor(nil)
	for _, want := range []string{"what they say they still have to do (tasks_save).", "A thing they still have to do beside what they ask of you, an appointment, or what they ask you to note: tasks_save,",
		"A plan, a list or a message they ask you to write is not one: do it and add nothing."} {
		if !strings.Contains(said, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	for _, tool := range r.srv.taskTools() {
		if tool.name != "tasks_save" {
			continue
		}
		for _, want := range []string{"The user still has something to do beside what they ask of you now, has an appointment, or asks you to note one: add it",
			"A plan, a list or a message they ask you to write or work out is not one: do it and add nothing."} {
			if !strings.Contains(tool.description, want) {
				t.Errorf("tasks_save lacks %q: %s", want, tool.description)
			}
		}
		return
	}
	t.Fatal("no tasks_save")
}
