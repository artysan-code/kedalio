package protocol

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The plugin's SessionStart hook is declared to the user (README, docs/local.md): it must stay a plain local command
// that prints one context message and nothing else.
func TestPluginSessionStartHook(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "plugin", "hooks", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type    string `json:"type"`
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Hooks) != 1 || len(cfg.Hooks["SessionStart"]) != 1 {
		t.Fatalf("the plugin declares only one SessionStart hook, got %v", cfg.Hooks)
	}
	h := cfg.Hooks["SessionStart"][0].Hooks
	if len(h) != 1 || h[0].Type != "command" || !strings.Contains(h[0].Command, "${CLAUDE_PLUGIN_ROOT}/hooks/") {
		t.Fatalf("hook must run one script from the plugin folder: %+v", h)
	}

	script := filepath.Join("..", "plugin", "hooks", "session-start.sh")
	out, err := exec.Command("sh", script).Output()
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		HookSpecificOutput struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("script output is not JSON: %v\n%s", err, out)
	}
	if res.HookSpecificOutput.HookEventName != "SessionStart" || !strings.Contains(res.HookSpecificOutput.AdditionalContext, "session_start") {
		t.Fatalf("unexpected output: %s", out)
	}

	body, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"curl", "wget", "KEDALIO_", "TOKEN", "SECRET"} {
		if strings.Contains(string(body), bad) {
			t.Errorf("the hook must not touch the network or secrets: found %q", bad)
		}
	}
}
