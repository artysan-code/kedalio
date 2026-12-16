package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeClaude puts a `claude` on a PATH of its own. list is what `plugin list` prints; fail makes `plugin update` fail.
func fakeClaude(t *testing.T, list string, fail bool) (log string) {
	needUnix(t)
	dir := t.TempDir()
	log = filepath.Join(dir, "calls")
	code := "0"
	if fail {
		code = "1"
	}
	body := "#!/bin/sh\necho \"$*\" >> '" + log + "'\n" +
		"if [ \"$2\" = list ]; then printf '%s\\n' '" + list + "'; exit 0; fi\n" +
		"echo 'plugin said something'; exit " + code + "\n"
	os.WriteFile(filepath.Join(dir, "claude"), []byte(body), 0o755)
	t.Setenv("PATH", dir)
	return log
}

func TestNoClaudeNoPlugin(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if r, found, _ := UpdatePlugins(ctx); found || len(r) != 0 {
		t.Errorf("%v %v", r, found)
	}
}

func TestOnlyInstalledPluginsAreUpdated(t *testing.T) {
	log := fakeClaude(t, "  > kedalio-local@kedalio\n    Version: 1.7.0\n  > other@market", false)
	r, found, _ := UpdatePlugins(ctx)
	if !found || len(r) != 1 || r[0].Name != "kedalio-local@kedalio" || r[0].Err != nil {
		t.Fatalf("%+v %v", r, found)
	}
	calls := read(t, log)
	if !strings.Contains(calls, "plugin update kedalio-local@kedalio") || strings.Contains(calls, "kedalio-server") {
		t.Errorf("calls:\n%s", calls)
	}
}

func TestClaudeWithoutOurPluginsDoesNothing(t *testing.T) {
	log := fakeClaude(t, "  > other@market", false)
	if r, found, _ := UpdatePlugins(ctx); !found || len(r) != 0 {
		t.Errorf("%v %v", r, found)
	}
	if strings.Contains(read(t, log), "update") {
		t.Error("an update was run")
	}
}

func TestPluginFailureIsReportedWithTheCommand(t *testing.T) {
	fakeClaude(t, "kedalio-server@kedalio", true)
	r, _, _ := UpdatePlugins(ctx)
	if len(r) != 1 || r[0].Err == nil || r[0].Command != "claude plugin update kedalio-server@kedalio" || !strings.Contains(r[0].Output, "plugin said") {
		t.Errorf("%+v", r)
	}
}

// claudeScript puts a `claude` with the given shell body on a PATH of its own.
func claudeScript(t *testing.T, body string) {
	needUnix(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\n"+body+"\n"), 0o755)
	t.Setenv("PATH", dir)
}

func TestAFailingListIsNotNoPluginInstalled(t *testing.T) {
	claudeScript(t, "echo 'not logged in' >&2; exit 3")
	r, found, err := UpdatePlugins(ctx)
	if !found || len(r) != 0 || err == nil {
		t.Errorf("%v %v %v", r, found, err)
	}
}

func TestATimedOutListIsNotNoPluginInstalled(t *testing.T) {
	claudeScript(t, "while :; do :; done")
	old := listTimeout
	t.Cleanup(func() { listTimeout = old })
	listTimeout = 100 * time.Millisecond
	_, found, err := UpdatePlugins(ctx)
	if !found || err == nil || !strings.Contains(err.Error(), "longer than") {
		t.Errorf("%v %v", found, err)
	}
}
