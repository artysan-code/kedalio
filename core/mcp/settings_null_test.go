package mcp

import (
	"strings"
	"testing"
)

// some clients send null as the string "null", because the value property has no type in the schema
func TestSettingsSetReadsTheStringNullAsNullForEnvironmentsAndSession(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a", "name": "work/a"})
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/c", "name": "work/c"})
	envs := []any{map[string]any{"name": "live", "kind": "production"}}
	for _, key := range []string{"environments", "session"} {
		var v any = envs
		if key == "session" {
			v = map[string]any{"mode": "work"}
		}
		for _, null := range []string{"null", " null "} {
			mustCall(t, s, "settings_set", map[string]any{"key": "project.work/a." + key, "value": v})
			if b := mustCall(t, s, "settings_get", map[string]any{"key": "project.work/a." + key}); b["origin"] != "own" {
				t.Fatalf("%s not set: %v", key, b)
			}
			mustCall(t, s, "settings_set", map[string]any{"key": "project.work/a." + key, "value": null})
			if b := mustCall(t, s, "settings_get", map[string]any{"key": "project.work/a." + key}); b["origin"] == "own" {
				t.Errorf("%s %q did not reset: %v", key, null, b)
			}
		}
	}
	// after a reset the rename does not report «both have the setting»
	mustCall(t, s, "settings_set", map[string]any{"key": "project.work/a.environments", "value": envs})
	mustCall(t, s, "settings_set", map[string]any{"key": "project.work/c.environments", "value": envs})
	mustCall(t, s, "settings_set", map[string]any{"key": "project.work/c.environments", "value": "null"})
	if out, failed := call(t, s, "projects_link", map[string]any{"op": "rename", "project": "work/c", "name": "work/a"}); failed ||
		strings.Contains(refusedText(t, out), "both have") {
		t.Errorf("rename after reset: %v", out)
	}
}

func TestSettingsSetTakesJSONHeldInAStringForEnvironmentsAndSessionOnly(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a", "name": "work/a"})
	mustCall(t, s, "settings_set", map[string]any{"key": "project.work/a.session", "value": `{"mode":"design"}`})
	if b := mustCall(t, s, "settings_get", map[string]any{"key": "project.work/a.session"}); b["origin"] != "own" {
		t.Errorf("session from a string: %v", b)
	}
	mustCall(t, s, "settings_set", map[string]any{"key": "project.work/a.environments", "value": `[{"name":"live","kind":"production"}]`})
	if b := mustCall(t, s, "settings_get", map[string]any{"key": "project.work/a.environments"}); b["origin"] != "own" {
		t.Errorf("environments from a string: %v", b)
	}
	// any other key keeps its value as it is: the string "null" is not a repository address
	if out, failed := call(t, s, "settings_set", map[string]any{"key": "project.work/a.repo", "value": "null"}); !failed {
		t.Errorf("repo null: %v", out)
	}
}
