package update

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// PluginNames are the two plugins of this project, as `claude plugin` names them.
var PluginNames = []string{"kedalio-local@kedalio", "kedalio-server@kedalio"}

// PluginResult is one `claude plugin update` that was run.
type PluginResult struct {
	Name string
	// Command is what to run by hand when Err is set.
	Command string
	Err     error
	// Output is the tail of what the command printed, for the error line.
	Output string
}

// listTimeout bounds `claude plugin list`; a test shortens it.
var listTimeout = 30 * time.Second

// UpdatePlugins updates the plugins of ours that Claude Code has installed. It runs `claude` with explicit arguments (no
// shell), never installs a plugin that is not there, and reports each failure apart: the binaries are already replaced
// when this runs. found is false when `claude` is not on PATH. listErr is set when `claude plugin list` failed or timed
// out: then nobody knows whether a plugin is installed, which is not the same as none being installed.
func UpdatePlugins(ctx context.Context) (results []PluginResult, found bool, listErr error) {
	bin, err := exec.LookPath("claude")
	if err != nil {
		return nil, false, nil
	}
	lctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	list, err := exec.CommandContext(lctx, bin, "plugin", "list").Output()
	if err != nil {
		if lctx.Err() != nil {
			err = fmt.Errorf("`claude plugin list` took longer than %s", listTimeout)
		}
		return nil, true, err
	}
	have := map[string]bool{}
	for _, f := range strings.Fields(string(list)) {
		have[f] = true
	}
	for _, name := range PluginNames {
		if !have[name] {
			continue
		}
		uctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		out, err := exec.CommandContext(uctx, bin, "plugin", "update", name).CombinedOutput()
		cancel()
		r := PluginResult{Name: name, Command: "claude plugin update " + name, Err: err, Output: tail(string(out), 300)}
		results = append(results, r)
	}
	return results, true, nil
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = "…" + s[len(s)-n:]
	}
	return s
}

// ManualPluginCommands are the lines to print when the plugin could not be looked at or updated.
func ManualPluginCommands() string {
	return fmt.Sprintf("  claude plugin update %s   (or %s)", PluginNames[0], PluginNames[1])
}
