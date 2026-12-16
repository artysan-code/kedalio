package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// rewrite sends every request to the test server whatever host it names, keeping the https URL the code asked for.
type rewrite struct{ to *url.URL }

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	c := req.Clone(req.Context())
	c.URL.Scheme, c.URL.Host = r.to.Scheme, r.to.Host
	return http.DefaultTransport.RoundTrip(c)
}

func fakeSource(t *testing.T, h http.Handler) (Source, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return Source{Client: &http.Client{Transport: rewrite{u}}}, &n
}

func needUnix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake programs are shell scripts")
	}
}

func script(version string) string { return "#!/bin/sh\necho 'kedalio-core " + version + "'\n" }

type entry struct{ name, body string }

func tarGz(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: 0o755, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		if strings.HasPrefix(e.body, "->") {
			h = &tar.Header{Name: e.name, Typeflag: tar.TypeSymlink, Linkname: e.body[2:]}
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func release(version string) []entry {
	return []entry{
		{"kedalio-linux-amd64/LICENSE", "x"},
		{"kedalio-linux-amd64/kedalio-core", script(version)},
		{"kedalio-linux-amd64/kedalio-restore", "#!/bin/sh\necho restore " + version + "\n"},
	}
}

func sumsOf(name string, data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:]) + "  " + name + "\n"
}

// releaseServer serves a release's SHA256SUMS and archive; sums may be replaced to test a bad line.
func releaseServer(t *testing.T, archive []byte, sums string) (Source, *atomic.Int32) {
	return fakeSource(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/SHA256SUMS"):
			w.Write([]byte(sums))
		case strings.HasSuffix(r.URL.Path, "/kedalio-linux-amd64.tar.gz"):
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
}

// folder is an install of the old version: the two programs, each a script that says which they are.
func folder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "kedalio-core"), []byte(script("1.7.0")), 0o755)
	os.WriteFile(filepath.Join(dir, "kedalio-restore"), []byte("old restore"), 0o755)
	return dir
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// untouched fails unless the folder still holds exactly the old pair and no leftovers.
func untouched(t *testing.T, dir string) {
	t.Helper()
	if read(t, filepath.Join(dir, "kedalio-core")) != script("1.7.0") || read(t, filepath.Join(dir, "kedalio-restore")) != "old restore" {
		t.Error("the old pair was changed")
	}
	if left := leftovers(dir); len(left) != 0 {
		t.Errorf("leftovers: %v", left)
	}
}

// leftovers lists what is in dir besides the two programs and the empty lock file, which stays by design.
func leftovers(dir string) []string {
	var out []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		switch e.Name() {
		case "kedalio-core", "kedalio-restore", lockName:
		default:
			out = append(out, e.Name())
		}
	}
	return out
}

var v190 = Version{Major: 1, Minor: 9}

func TestInstallReplacesThePair(t *testing.T) {
	needUnix(t)
	a := tarGz(t, release("1.9.0")...)
	src, _ := releaseServer(t, a, sumsOf("kedalio-linux-amd64.tar.gz", a))
	dir := folder(t)
	if err := src.Install(ctx, v190, dir, "linux", "amd64"); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(dir, "kedalio-core")) != script("1.9.0") || !strings.Contains(read(t, filepath.Join(dir, "kedalio-restore")), "restore 1.9.0") {
		t.Error("the pair is not the new one")
	}
	if left := leftovers(dir); len(left) != 0 {
		t.Errorf("leftovers in %v", left)
	}
}

func TestInstallRefusals(t *testing.T) {
	needUnix(t)
	good := tarGz(t, release("1.9.0")...)
	for name, c := range map[string]struct {
		archive []byte
		sums    func([]byte) string
		want    string
	}{
		"bad checksum":   {good, func([]byte) string { return strings.Repeat("0", 64) + "  kedalio-linux-amd64.tar.gz\n" }, "does not match"},
		"no line":        {good, func(a []byte) string { return sumsOf("other.tar.gz", a) }, "no valid line"},
		"short checksum": {good, func([]byte) string { return "abcd  kedalio-linux-amd64.tar.gz\n" }, "no valid line"},
		"no restore":     {tarGz(t, release("1.9.0")[:2]...), nil, "no kedalio-restore"},
		"twice":          {tarGz(t, append(release("1.9.0"), entry{"b/kedalio-core", "x"})...), nil, "twice"},
		"wrong version":  {tarGz(t, release("1.8.5")...), nil, "did not report"},
		"not an archive": {[]byte("hello"), nil, "cannot read"},
		"link not file":  {tarGz(t, entry{"a/kedalio-core", "->/bin/sh"}, entry{"a/kedalio-restore", "x"}), nil, "no kedalio-core"},
	} {
		t.Run(name, func(t *testing.T) {
			sums := sumsOf("kedalio-linux-amd64.tar.gz", c.archive)
			if c.sums != nil {
				sums = c.sums(c.archive)
			}
			src, _ := releaseServer(t, c.archive, sums)
			dir := folder(t)
			err := src.Install(ctx, v190, dir, "linux", "amd64")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want %q", err, c.want)
			}
			untouched(t, dir)
		})
	}
}

func TestInstallHostileEntryNamesWriteNothingOutside(t *testing.T) {
	needUnix(t)
	outer := t.TempDir()
	dir := filepath.Join(outer, "bin")
	os.Mkdir(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "kedalio-core"), []byte(script("1.7.0")), 0o755)
	os.WriteFile(filepath.Join(dir, "kedalio-restore"), []byte("old restore"), 0o755)
	a := tarGz(t,
		entry{"../evil", "x"}, entry{"/tmp/evil-abs", "x"}, entry{"../../kedalio-core-evil", "x"},
		entry{"x/../kedalio-core", script("1.9.0")}, entry{"kedalio-restore", "new restore"})
	src, _ := releaseServer(t, a, sumsOf("kedalio-linux-amd64.tar.gz", a))
	if err := src.Install(ctx, v190, dir, "linux", "amd64"); err != nil {
		t.Fatal(err)
	}
	// the two names are matched by their last element and written under our own names; the others are ignored
	left, _ := os.ReadDir(outer)
	if len(left) != 1 {
		t.Errorf("something was written beside the folder: %v", left)
	}
	if _, err := os.Stat("/tmp/evil-abs"); err == nil {
		t.Error("an absolute path was written")
	}
}

func TestInstallDownloadLimits(t *testing.T) {
	needUnix(t)
	a := tarGz(t, release("1.9.0")...)
	old := maxArchive
	t.Cleanup(func() { maxArchive = old })
	maxArchive = int64(len(a)) - 1
	src, _ := releaseServer(t, a, sumsOf("kedalio-linux-amd64.tar.gz", a))
	dir := folder(t)
	if err := src.Install(ctx, v190, dir, "linux", "amd64"); err == nil || !strings.Contains(err.Error(), "bytes") {
		t.Fatalf("an archive over the limit: %v", err)
	}
	untouched(t, dir)

	// a server that lies about the length: no Content-Length, more bytes than allowed
	maxArchive = 100
	src, _ = fakeSource(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "SHA256SUMS") {
			w.Write([]byte(strings.Repeat("0", 64) + "  kedalio-linux-amd64.tar.gz\n"))
			return
		}
		w.(http.Flusher).Flush()
		w.Write(bytes.Repeat([]byte("x"), 5000))
	}))
	if err := src.Install(ctx, v190, dir, "linux", "amd64"); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("an unbounded body: %v", err)
	}
	untouched(t, dir)
}

func TestInstallTruncatedDownload(t *testing.T) {
	needUnix(t)
	a := tarGz(t, release("1.9.0")...)
	src, _ := fakeSource(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "SHA256SUMS") {
			w.Write([]byte(sumsOf("kedalio-linux-amd64.tar.gz", a)))
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(a)))
		w.Write(a[:len(a)/2]) // the handler ends early: the connection is cut
	}))
	dir := folder(t)
	if err := src.Install(ctx, v190, dir, "linux", "amd64"); err == nil {
		t.Fatal("a truncated download was accepted")
	}
	untouched(t, dir)
}

func TestInstallMissingAsset(t *testing.T) {
	src, _ := fakeSource(t, http.NotFoundHandler())
	dir := folder(t)
	if err := src.Install(ctx, v190, dir, "linux", "amd64"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err %v", err)
	}
	untouched(t, dir)
}

func TestInterruptedReplacementKeepsTheOldPair(t *testing.T) {
	needUnix(t)
	a := tarGz(t, release("1.9.0")...)
	src, _ := releaseServer(t, a, sumsOf("kedalio-linux-amd64.tar.gz", a))
	// the renames of swap outside Windows, in order: core in, restore in; each one in turn fails
	for fail := 1; fail <= 2; fail++ {
		t.Run(fmt.Sprint("call ", fail), func(t *testing.T) {
			calls := 0
			old := rename
			t.Cleanup(func() { rename = old })
			rename = func(a, b string) error {
				calls++
				if calls == fail {
					return errors.New("disk said no")
				}
				return os.Rename(a, b)
			}
			dir := folder(t)
			if err := src.Install(ctx, v190, dir, "linux", "amd64"); err == nil || !strings.Contains(err.Error(), "disk said no") {
				t.Fatalf("err %v", err)
			}
			untouched(t, dir)
		})
	}
}

func TestInstallWindowsZip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range []string{"kedalio-windows-amd64/kedalio-core.exe", "kedalio-windows-amd64/kedalio-restore.exe", "kedalio-windows-amd64/README.md"} {
		w, _ := zw.Create(n)
		w.Write([]byte("body of " + n))
	}
	zw.Close()
	p := filepath.Join(t.TempDir(), "a.zip")
	os.WriteFile(p, buf.Bytes(), 0o600)
	dir := t.TempDir()
	got, err := extract(p, dir, "kedalio-windows-amd64.zip", Names("windows"))
	if err != nil || len(got) != 2 || read(t, got["kedalio-core.exe"]) != "body of kedalio-windows-amd64/kedalio-core.exe" {
		t.Fatalf("%v %v", got, err)
	}
}

func TestLocate(t *testing.T) {
	if inContainer() {
		t.Skip("this test runs in a container")
	}
	dir := t.TempDir()
	if got := Locate(filepath.Join(dir, "kedalio-core"), "linux"); got != Replaceable {
		t.Errorf("a plain folder: %v", got)
	}
	for _, p := range []string{"/usr/bin/kedalio-core", "/opt/homebrew/Cellar/kedalio/1.8.0/bin/kedalio-core", "/nix/store/x-kedalio/bin/kedalio-core"} {
		if got := Locate(p, "linux"); got != FromPackage {
			t.Errorf("%s: %v", p, got)
		}
	}
	if os.Geteuid() != 0 && runtime.GOOS != "windows" {
		os.Chmod(dir, 0o500)
		t.Cleanup(func() { os.Chmod(dir, 0o700) })
		if got := Locate(filepath.Join(dir, "kedalio-core"), "linux"); got != ReadOnly {
			t.Errorf("a read-only folder: %v", got)
		}
	}
}

func TestSweepRemovesLeftovers(t *testing.T) {
	dir := folder(t)
	os.WriteFile(filepath.Join(dir, "kedalio-core.old"), []byte("x"), 0o755)
	os.MkdirAll(filepath.Join(dir, ".kedalio-update-123"), 0o755)
	sweep(dir, Names("linux"))
	untouched(t, dir)
}
