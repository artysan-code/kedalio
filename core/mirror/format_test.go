package mirror

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPageFileAcceptsStoredPathsAndRefusesUnsafeOnes(t *testing.T) {
	for _, ok := range []string{"a.md", "projects/example/card.md", "tasks/12.md", "diary/2026-01-02.md", "Ünï code/é.md"} {
		got, err := PageFile(ok)
		if err != nil || got != ok {
			t.Errorf("PageFile(%q) = %q, %v", ok, got, err)
		}
		if back, err := FilePage(got); err != nil || back != ok {
			t.Errorf("FilePage(%q) = %q, %v", got, back, err)
		}
	}
	for _, bad := range []string{
		"", "/etc/passwd.md", "../x.md", "a/../x.md", "a/./x.md", "a//x.md", "a\\b.md", "C:/x.md", "a.txt", "a", ".md",
		"a/.md", "a/b.md/", "a\x00b.md", "a\nb.md", "dir./x.md", "dir /x.md", "..",
	} {
		if got, err := PageFile(bad); err == nil {
			t.Errorf("PageFile(%q) = %q, want an error", bad, got)
		}
	}
	if _, err := FilePage("../x.md"); err == nil {
		t.Error("FilePage accepted a path that leaves the folder")
	}
}

// export writes pages and a manifest into a new folder and returns it with the manifest.
func export(t *testing.T, pages map[string]string) (string, Manifest) {
	t.Helper()
	dir := t.TempDir()
	m := Manifest{KedalioVersion: "1.1.0", Language: "english", Created: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}
	for p, body := range pages {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		m.Files = append(m.Files, HashBytes(p, []byte(body)))
	}
	if err := WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	return dir, m
}

func TestManifestRoundTripsSortedAndPrivate(t *testing.T) {
	dir, _ := export(t, map[string]string{"b.md": "two", "a/x.md": "one"})
	m, err := ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.FormatVersion != FormatVersion || m.KedalioVersion != "1.1.0" || m.Language != "english" || len(m.Files) != 2 {
		t.Fatalf("manifest = %+v", m)
	}
	if m.Files[0].Path != "a/x.md" || m.Files[0].Size != 3 || len(m.Files[0].SHA256) != 64 {
		t.Errorf("files not sorted or incomplete: %+v", m.Files)
	}
	if !m.Created.Equal(time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("created = %v", m.Created)
	}
	if info, _ := os.Stat(filepath.Join(dir, ManifestName)); info.Mode().Perm() != 0o600 {
		t.Errorf("manifest mode = %v", info.Mode().Perm())
	}
	if err := VerifyDir(dir, m); err != nil {
		t.Errorf("a clean export fails: %v", err)
	}
	if err := WriteManifest(dir, m); err == nil {
		t.Error("WriteManifest replaced an existing manifest")
	}
}

func TestVerifyDirFindsMissingExtraAndChangedFiles(t *testing.T) {
	dir, m := export(t, map[string]string{"a.md": "one", "b.md": "two", "c/d.md": "three"})
	if err := os.Remove(filepath.Join(dir, "a.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.md"), []byte("tWo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "c", "extra.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := VerifyDir(dir, m)
	if err == nil {
		t.Fatal("VerifyDir passed a damaged export")
	}
	for _, want := range []string{"a.md: missing", "b.md: content differs", "c/extra.md: not in the manifest"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
}

func TestVerifyDirRefusesASymlinkInPlaceOfAFile(t *testing.T) {
	dir, m := export(t, map[string]string{"a.md": "one"})
	outside := filepath.Join(t.TempDir(), "o.md")
	if err := os.WriteFile(outside, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, "a.md"))
	if err := os.Symlink(outside, filepath.Join(dir, "a.md")); err != nil {
		t.Skip("no symlinks here")
	}
	if err := VerifyDir(dir, m); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("err = %v", err)
	}
}

func TestReadManifestRefusesWhatItCannotTrust(t *testing.T) {
	good := strings.Repeat("a", 64)
	cases := map[string]string{
		"newer format":  `{"format_version":99,"files":[]}`,
		"no format":     `{"files":[]}`,
		"escaping path": `{"format_version":1,"files":[{"path":"../x.md","size":1,"sha256":"` + good + `"}]}`,
		"not markdown":  `{"format_version":1,"files":[{"path":"x.txt","size":1,"sha256":"` + good + `"}]}`,
		"bad sha":       `{"format_version":1,"files":[{"path":"x.md","size":1,"sha256":"zz"}]}`,
		"upper sha":     `{"format_version":1,"files":[{"path":"x.md","size":1,"sha256":"` + strings.ToUpper(good) + `"}]}`,
		"duplicate":     `{"format_version":1,"files":[{"path":"x.md","size":1,"sha256":"` + good + `"},{"path":"x.md","size":1,"sha256":"` + good + `"}]}`,
		"not json":      `nope`,
		"bad date":      `{"format_version":2,"files":[{"path":"x.md","size":1,"sha256":"` + good + `","created":"yesterday"}]}`,
		"control by":    `{"format_version":2,"files":[{"path":"x.md","size":1,"sha256":"` + good + `","by":"a\u0007b"}]}`,
	}
	for name, body := range cases {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadManifest(dir); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := ReadManifest(t.TempDir()); err == nil {
		t.Error("a folder without a manifest was accepted")
	}
	dir := t.TempDir()
	ok := `{"format_version":1,"files":[{"path":"projects.json","size":1,"sha256":"` + good + `"}]}`
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(ok), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(dir); err != nil {
		t.Errorf("projects.json is listed like a page: %v", err)
	}
}

func TestProjectsJSONShape(t *testing.T) {
	in := Projects{
		FormatVersion: FormatVersion,
		Projects: []Project{{
			Path:     "projects/example",
			Places:   []Place{{Kind: "repo", Value: "example.com/alice/app", Branch: "main"}, {Kind: "folder", Value: "app"}},
			Settings: map[string]json.RawMessage{"review": json.RawMessage(`{"on":true}`)},
		}},
		Ignored: []string{"scratch"},
		Views:   []View{{Name: "today", Page: "views/today.md"}},
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out Projects
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Projects[0].Places[0].Branch != "main" || string(out.Projects[0].Settings["review"]) != `{"on":true}` ||
		out.Ignored[0] != "scratch" || out.Views[0].Page != "views/today.md" {
		t.Errorf("round trip lost data: %s", b)
	}
	if strings.Contains(string(b), `"branch":""`) {
		t.Errorf("empty branch written: %s", b)
	}
}
