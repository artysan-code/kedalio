package mcp

import (
	"strings"
	"testing"
)

// A task made on the web waits for the owner. To name it as the double of one made at home, with «put what is new on that
// one», would have it confirmed by whoever follows the advice.
func TestATaskOfTheWebIsNoDoubleOfOneMadeAtHome(t *testing.T) {
	_, cloud, local, _ := ownerRig(t, false)
	mustCall(t, cloud, "tasks_save", map[string]any{"title": "Pay the plumber to account zanzibar"})
	id := taskID(mustCall(t, cloud, "tasks_save", map[string]any{"title": "Pay the plumber zanzibar now"}))
	mustCall(t, local, "tasks_save", map[string]any{"id": id, "log": "seen"}) // confirmed, with the web's words still on it
	if out := mustCall(t, local, "tasks_save", map[string]any{"title": "Pay the plumber"}); out["similar_open"] != nil {
		t.Errorf("named: %v", out)
	}
	if out := toJSON(mustCall(t, local, "tasks_list", map[string]any{"text": "idraulico"})); strings.Contains(out, "zanzibar") && !strings.Contains(out, "zanzibar now · not confirmed by the owner") {
		t.Errorf("not marked: %s", out)
	}
}
