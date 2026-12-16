package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kedalio/core/update"
)

type toFake struct{ to *url.URL }

func (r toFake) RoundTrip(req *http.Request) (*http.Response, error) {
	c := req.Clone(req.Context())
	c.URL.Scheme, c.URL.Host = r.to.Scheme, r.to.Host
	return http.DefaultTransport.RoundTrip(c)
}

func coreScript(v string) string { return "#!/bin/sh\necho 'kedalio-core " + v + "'\n" }

// fakeRelease serves latest = tag and a linux archive whose programs report that version.
func fakeRelease(t *testing.T, tag string) (update.Source, *int) {
	t.Helper()
	ver := strings.TrimPrefix(tag, "v")
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range [][2]string{{"kedalio-linux-amd64/kedalio-core", coreScript(ver)}, {"kedalio-linux-amd64/kedalio-restore", "restore " + ver}} {
		tw.WriteHeader(&tar.Header{Name: f[0], Mode: 0o755, Size: int64(len(f[1])), Typeflag: tar.TypeReg})
		tw.Write([]byte(f[1]))
	}
	tw.Close()
	gz.Close()
	sum := sha256.Sum256(buf.Bytes())
	n := new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*n++
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases/latest"):
			w.Write([]byte(`{"tag_name":"` + tag + `"}`))
		case strings.HasSuffix(r.URL.Path, "SHA256SUMS"):
			w.Write([]byte(hex.EncodeToString(sum[:]) + "  kedalio-linux-amd64.tar.gz\n"))
		case strings.HasSuffix(r.URL.Path, ".tar.gz"):
			w.Write(buf.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return update.Source{Client: &http.Client{Transport: toFake{u}}}, n
}

// install makes a folder with an old pair and returns the environment of a run from it, through a symlink in another folder.
func install(t *testing.T, src update.Source, tty bool, input string) (env updateEnv, dir string, out, errw *bytes.Buffer) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	dir = t.TempDir()
	os.WriteFile(filepath.Join(dir, "kedalio-core"), []byte(coreScript("1.7.0")), 0o755)
	os.WriteFile(filepath.Join(dir, "kedalio-restore"), []byte("old restore"), 0o755)
	link := filepath.Join(t.TempDir(), "kedalio-core")
	if err := os.Symlink(filepath.Join(dir, "kedalio-core"), link); err != nil {
		t.Fatal(err)
	}
	out, errw = new(bytes.Buffer), new(bytes.Buffer)
	t.Setenv("PATH", t.TempDir()) // no claude unless a test adds one
	return updateEnv{src: src, exe: func() (string, error) { return link, nil }, goos: "linux", goarch: "amd64",
		tty: tty, in: strings.NewReader(input), out: out, errw: errw}, dir, out, errw
}

func asVersion(t *testing.T, v string) {
	old := version
	t.Cleanup(func() { version = old })
	version = v
}

func readFile(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUpdateCheckChangesNothing(t *testing.T) {
	asVersion(t, "1.7.0")
	src, _ := fakeRelease(t, "v1.8.0")
	env, dir, out, _ := install(t, src, true, "")
	if err := runUpdate(context.Background(), []string{"-check"}, env); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"1.7.0", "1.8.0", "releases/tag/v1.8.0"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
	if readFile(t, filepath.Join(dir, "kedalio-core")) != coreScript("1.7.0") {
		t.Error("-check changed the program")
	}
}

func TestUpdateYesReplacesThroughASymlinkAndTellsToRestart(t *testing.T) {
	asVersion(t, "1.7.0")
	src, _ := fakeRelease(t, "v1.8.0")
	env, dir, out, _ := install(t, src, false, "")
	if err := runUpdate(context.Background(), []string{"-yes"}, env); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(dir, "kedalio-core")) != coreScript("1.8.0") || readFile(t, filepath.Join(dir, "kedalio-restore")) != "restore 1.8.0" {
		t.Error("the real files beside the symlink's target were not replaced")
	}
	if !strings.Contains(out.String(), "Restart") || !strings.Contains(out.String(), "No Kedalio plugin") && !strings.Contains(out.String(), "not on PATH") {
		t.Errorf("output:\n%s", out)
	}
}

func TestUpdateWithoutTerminalAndWithoutYesChangesNothing(t *testing.T) {
	asVersion(t, "1.7.0")
	src, _ := fakeRelease(t, "v1.8.0")
	env, dir, _, _ := install(t, src, false, "y\n")
	err := runUpdate(context.Background(), nil, env)
	if err == nil || !strings.Contains(err.Error(), "no terminal") || !strings.Contains(err.Error(), "-yes") {
		t.Fatalf("err %v", err)
	}
	if readFile(t, filepath.Join(dir, "kedalio-core")) != coreScript("1.7.0") {
		t.Error("changed without asking")
	}
}

func TestUpdateAsksAndAnswersNoOrYes(t *testing.T) {
	asVersion(t, "1.7.0")
	src, _ := fakeRelease(t, "v1.8.0")
	env, dir, out, _ := install(t, src, true, "n\n")
	if err := runUpdate(context.Background(), nil, env); err != nil || !strings.Contains(out.String(), "Nothing was changed") {
		t.Fatalf("%v\n%s", err, out)
	}
	if readFile(t, filepath.Join(dir, "kedalio-core")) != coreScript("1.7.0") {
		t.Error("changed after a no")
	}
	env.in = strings.NewReader("y\n")
	if err := runUpdate(context.Background(), nil, env); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(dir, "kedalio-core")) != coreScript("1.8.0") {
		t.Error("not changed after a yes")
	}
}

func TestUpdateNeverDowngradesAndHandlesDevBuilds(t *testing.T) {
	for build, want := range map[string]string{
		"1.8.0": "Already up to date", "1.9.0": "newer than the latest", "1.9.0-rc.1": "newer than the latest",
		"dev": "development build", "1.7.0-3-gabc1234": "development build",
	} {
		asVersion(t, build)
		src, hits := fakeRelease(t, "v1.8.0")
		env, dir, out, _ := install(t, src, true, "y\n")
		if err := runUpdate(context.Background(), []string{"-yes"}, env); err != nil || !strings.Contains(out.String(), want) {
			t.Errorf("%s: %v\n%s", build, err, out)
		}
		if readFile(t, filepath.Join(dir, "kedalio-core")) != coreScript("1.7.0") || *hits != 1 {
			t.Errorf("%s: the program was touched or the archive fetched (%d requests)", build, *hits)
		}
	}
}

func TestUpdateRefusesWhenTheFolderCannotBeWritten(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	asVersion(t, "1.7.0")
	src, hits := fakeRelease(t, "v1.8.0")
	env, dir, _, _ := install(t, src, true, "y\n")
	os.Chmod(dir, 0o500)
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	err := runUpdate(context.Background(), []string{"-yes"}, env)
	if err == nil || !strings.Contains(err.Error(), "not writable") || !strings.Contains(err.Error(), "get.sh") || *hits != 1 {
		t.Fatalf("err %v, %d requests", err, *hits)
	}
}

func TestUpdateRefusesAProgramThatIsNotCalledKedalioCore(t *testing.T) {
	asVersion(t, "1.7.0")
	src, _ := fakeRelease(t, "v1.8.0")
	env, dir, _, _ := install(t, src, true, "")
	env.exe = func() (string, error) { return filepath.Join(dir, "kedalio-restore"), nil }
	if err := runUpdate(context.Background(), []string{"-yes"}, env); err == nil || !strings.Contains(err.Error(), "not kedalio-core") {
		t.Fatalf("err %v", err)
	}
}

// claude on PATH that lists our plugin; its update fails (or not)
func withClaude(t *testing.T, failUpdate bool) {
	dir := t.TempDir()
	code := "0"
	if failUpdate {
		code = "1"
	}
	os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\nif [ \"$2\" = list ]; then echo 'kedalio-local@kedalio'; exit 0; fi\necho boom; exit "+code+"\n"), 0o755)
	t.Setenv("PATH", dir)
}

func TestUpdatePluginFailureIsReportedApartFromTheProgram(t *testing.T) {
	asVersion(t, "1.7.0")
	src, _ := fakeRelease(t, "v1.8.0")
	env, dir, out, errw := install(t, src, false, "")
	withClaude(t, true)
	err := runUpdate(context.Background(), []string{"-yes"}, env)
	if err == nil || !strings.Contains(err.Error(), "plugin is not") {
		t.Fatalf("err %v", err)
	}
	if readFile(t, filepath.Join(dir, "kedalio-core")) != coreScript("1.8.0") || !strings.Contains(out.String(), "Updated kedalio-core") {
		t.Error("the program's success was lost")
	}
	if !strings.Contains(errw.String(), "claude plugin update kedalio-local@kedalio") {
		t.Errorf("no command to run by hand:\n%s", errw)
	}
}

func TestUpdatePluginUpdated(t *testing.T) {
	asVersion(t, "1.7.0")
	src, _ := fakeRelease(t, "v1.8.0")
	env, _, out, _ := install(t, src, false, "")
	withClaude(t, false)
	if err := runUpdate(context.Background(), []string{"-yes"}, env); err != nil || !strings.Contains(out.String(), "Plugin kedalio-local@kedalio updated") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestUpdateWhenClaudePluginListFailsIsNotNoPluginInstalled(t *testing.T) {
	asVersion(t, "1.7.0")
	src, _ := fakeRelease(t, "v1.8.0")
	env, dir, out, errw := install(t, src, false, "")
	cdir := t.TempDir()
	os.WriteFile(filepath.Join(cdir, "claude"), []byte("#!/bin/sh\necho 'not logged in' >&2; exit 3\n"), 0o755)
	t.Setenv("PATH", cdir)
	err := runUpdate(context.Background(), []string{"-yes"}, env)
	if err == nil || !strings.Contains(err.Error(), "could not be checked") {
		t.Fatalf("err %v: a failed list exits 0", err)
	}
	if readFile(t, filepath.Join(dir, "kedalio-core")) != coreScript("1.8.0") || strings.Contains(out.String(), "No Kedalio plugin") {
		t.Errorf("the program's success was lost, or it says none is installed:\n%s", out)
	}
	if !strings.Contains(errw.String(), "Could not check") || !strings.Contains(errw.String(), "claude plugin update kedalio-local@kedalio") {
		t.Errorf("no manual commands:\n%s", errw)
	}
}

func TestUpdateRepairsAMissingRestoreEvenWhenCoreIsTheLatest(t *testing.T) {
	asVersion(t, "1.8.0")
	src, _ := fakeRelease(t, "v1.8.0")
	env, dir, out, _ := install(t, src, false, "")
	os.WriteFile(filepath.Join(dir, "kedalio-core"), []byte(coreScript("1.8.0")), 0o755)
	os.Remove(filepath.Join(dir, "kedalio-restore"))
	if err := runUpdate(context.Background(), []string{"-yes"}, env); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(dir, "kedalio-restore")) != "restore 1.8.0" {
		t.Errorf("restore not repaired:\n%s", out)
	}
}

func TestUpdateRepairsAnInterruptedPairEvenWhenCoreIsTheLatest(t *testing.T) {
	asVersion(t, "1.8.0")
	src, _ := fakeRelease(t, "v1.8.0")
	env, dir, _, _ := install(t, src, false, "")
	// what a power cut between the two renames leaves: the new core, the old restore, the marker
	os.WriteFile(filepath.Join(dir, "kedalio-core"), []byte(coreScript("1.8.0")), 0o755)
	os.WriteFile(filepath.Join(dir, ".kedalio-update.pending"), []byte("x"), 0o600)
	if err := runUpdate(context.Background(), []string{"-yes"}, env); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(dir, "kedalio-restore")) != "restore 1.8.0" {
		t.Error("restore still the old one")
	}
	// and a second run has nothing to do
	var out bytes.Buffer
	env.out = &out
	if err := runUpdate(context.Background(), []string{"-yes"}, env); err != nil || !strings.Contains(out.String(), "Already up to date") {
		t.Errorf("%v\n%s", err, &out)
	}
}

func TestCheckSaysRepairAndNotUpdateWhenOnlyThePairIsBroken(t *testing.T) {
	asVersion(t, "1.8.0")
	src, _ := fakeRelease(t, "v1.8.0")
	env, dir, _, _ := install(t, src, false, "")
	os.Remove(filepath.Join(dir, "kedalio-restore"))
	var out bytes.Buffer
	env.out = &out
	if err := runUpdate(context.Background(), []string{"-check"}, env); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "To repair it") || strings.Contains(out.String(), "An update is available") {
		t.Errorf("-check said:\n%s", &out)
	}
}
