// Package mirror is the plain-text copy of an instance: every page as a Markdown file in a folder, a manifest that
// says what the folder must hold, and projects.json for what is not a page. This file is the format only. It exists so
// that the export, the import and a person with a text editor agree on one description, and so that a copy that was
// cut, edited or corrupted is found before anything is read from it. A copy is not a restore source: the encrypted,
// signed copies are (core/offsite).
package mirror

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// FormatVersion is the version of the manifest; a reader refuses a higher one. 2 added each page's created, updated and
// by to its manifest entry; a version 1 manifest, which has none, still reads and its pages are dated by the import.
const FormatVersion = 2

// ProjectsFormatVersion is the version of projects.json, whose layout version 2 of the manifest did not change.
const ProjectsFormatVersion = 1

// MaxFileSize is the most one file of an export may hold, a page or projects.json, and the manifest itself. An export
// folder is untrusted input and is read whole into memory, so a size the manifest names (or a file really has) above
// this is refused before anything is read.
const MaxFileSize = 32 << 20

// File names at the root of an export; neither can collide with a page, which always ends in .md.
const (
	ManifestName = "kedalio-export.json"
	ProjectsName = "projects.json"
)

// ManifestFile is one file of the export: its path relative to the folder (slash separated), size and sha256 (hex).
//
// For a page, Created, Updated (RFC 3339, as the memory keeps them) and By are what the memory holds for it. They are
// in the manifest, not in the page text, so that a page stays the text its author wrote. Empty for projects.json and
// in a format 1 export.
type ManifestFile struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Created string `json:"created,omitempty"`
	Updated string `json:"updated,omitempty"`
	By      string `json:"by,omitempty"`
}

// MaxSkew is how far ahead of the import's clock a page's date may be: a little for clocks that disagree, not a date
// that would put the page first in every list for good.
const MaxSkew = 24 * time.Hour

// checkFuture refuses a date later than now plus MaxSkew.
func (f ManifestFile) checkFuture(now time.Time) error {
	for _, v := range []string{f.Created, f.Updated} {
		if t, err := time.Parse(time.RFC3339Nano, v); err == nil && t.After(now.Add(MaxSkew)) {
			return fmt.Errorf("%s: %s has a date %s that is in the future (this import runs at %s)", ManifestName, f.Path, v, now.UTC().Format(time.RFC3339))
		}
	}
	return nil
}

// maxBy is the longest author name an export entry may hold.
const maxBy = 200

// checkMeta refuses a date that is not RFC 3339 and an author that is long or holds a control character.
func (f ManifestFile) checkMeta() error {
	var ts [2]time.Time
	for i, v := range []string{f.Created, f.Updated} {
		if v == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return fmt.Errorf("%s: %s has a date %q that is not RFC 3339", ManifestName, f.Path, v)
		}
		ts[i] = t
	}
	if !ts[0].IsZero() && !ts[1].IsZero() && ts[0].After(ts[1]) {
		return fmt.Errorf("%s: %s was created (%s) after it was updated (%s)", ManifestName, f.Path, f.Created, f.Updated)
	}
	if len(f.By) > maxBy {
		return fmt.Errorf("%s: %s has an author above %d bytes", ManifestName, f.Path, maxBy)
	}
	for _, r := range f.By {
		if r < 32 || r == 127 {
			return fmt.Errorf("%s: %s has an author with a control character", ManifestName, f.Path)
		}
	}
	return nil
}

// Manifest is kedalio-export.json. It lists every file except itself; projects.json is listed like a page.
type Manifest struct {
	FormatVersion  int            `json:"format_version"`
	KedalioVersion string         `json:"kedalio_version"`
	Language       string         `json:"language"`
	Created        time.Time      `json:"created"`
	Files          []ManifestFile `json:"files"`
}

// Place is a folder or a repository that belongs to a project (what core/projects keeps in project_places).
type Place struct {
	Kind   string `json:"kind"` // "folder" or "repo"
	Value  string `json:"value"`
	Branch string `json:"branch,omitempty"`
}

// Project is what the core knows about a project besides its card page: its places and its own settings. Path is the
// project path as the core keys it.
type Project struct {
	Path     string                     `json:"path"`
	Places   []Place                    `json:"places,omitempty"`
	Settings map[string]json.RawMessage `json:"settings,omitempty"`
}

// View is a saved view. A view is a page (`views/<name>`) and travels as that page; this entry only lists it, so that
// an import can tell which pages were views.
type View struct {
	Name string `json:"name"`
	Page string `json:"page"`
}

// Projects is projects.json.
type Projects struct {
	FormatVersion int       `json:"format_version"`
	Projects      []Project `json:"projects"`
	// Ignored are the folders the owner said are no project.
	Ignored []string `json:"ignored,omitempty"`
	Views   []View   `json:"views,omitempty"`
}

// PageFile maps a page path (as the memory stores it, ending in .md) to its path in the export folder. It refuses
// what could write outside the folder or be read differently on another system: an absolute path, "." or ".."
// segments, empty segments, backslashes, a drive letter or a colon in a segment, control characters, a name that is
// not .md, and the two reserved root names. Windows device names (nul, con, com1…) are not handled: such a page
// exports on Linux and macOS and may not be written on Windows.
func PageFile(page string) (string, error) {
	bad := func(why string) (string, error) {
		return "", fmt.Errorf("page path %q is not safe to export: %s", page, why)
	}
	if page == "" {
		return bad("empty")
	}
	if strings.HasPrefix(page, "/") {
		return bad("absolute")
	}
	if strings.ContainsRune(page, '\\') {
		return bad("backslash")
	}
	for _, r := range page {
		if r < 32 || r == 127 {
			return bad("control character")
		}
	}
	segs := strings.Split(page, "/")
	for _, s := range segs {
		switch {
		case s == "":
			return bad("empty segment")
		case s == "." || s == "..":
			return bad("dot segment")
		case strings.ContainsRune(s, ':'):
			return bad("colon in a segment")
		case strings.HasSuffix(s, ".") || strings.HasSuffix(s, " "):
			return bad("segment ends in a dot or a space")
		}
	}
	if len(segs[0]) >= 2 && segs[0][1] == ':' {
		return bad("drive letter")
	}
	last := segs[len(segs)-1]
	if !strings.HasSuffix(last, ".md") || last == ".md" {
		return bad("not a .md file")
	}
	return page, nil
}

// ObsidianProblem says why Obsidian, opening an export folder as a vault, would hide a page file or could not link to
// it, "" when the name is fine. The file is still written under the page's path (the import reads the path back), so
// this is a warning, not a rename. Obsidian's links use # ^ and | for headings, blocks and labels and [ ] for the link
// itself, so no [[link]] can name a file with them; a name that starts with a dot is hidden by Obsidian; one that ends
// in a dot or a space is not kept by Windows; the characters \ : * ? " < > | cannot be in a name on every system (the
// memory refuses most of them already).
func ObsidianProblem(file string) string {
	for _, seg := range strings.Split(file, "/") {
		switch {
		case strings.ContainsAny(seg, `\:*?"<>|`):
			return "a character a file name cannot hold on every system"
		case strings.ContainsAny(seg, "#^[]"):
			return "# ^ [ or ] in the name, which no link can write"
		case strings.HasPrefix(seg, "."):
			return "the name starts with a dot, so Obsidian hides it"
		case strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " "):
			return "the name ends in a dot or a space"
		}
	}
	return ""
}

// FilePage is the reverse of PageFile: a file path found in an export (or in a manifest) back to a page path. A
// path that PageFile would not have produced is refused, so a hand-edited manifest cannot point outside the folder.
func FilePage(file string) (string, error) {
	p, err := PageFile(file)
	if err != nil {
		return "", fmt.Errorf("file path %q is not a page file: %w", file, err)
	}
	return p, nil
}

// HashBytes is the manifest entry of a file's content.
func HashBytes(file string, data []byte) ManifestFile {
	sum := sha256.Sum256(data)
	return ManifestFile{Path: file, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
}

// WriteManifest writes the manifest as indented JSON with the files sorted by path, mode 0600, and refuses to replace
// a file that exists (an export folder is new or empty).
func WriteManifest(dir string, m Manifest) error {
	m.FormatVersion = FormatVersion
	m.Files = append([]ManifestFile(nil), m.Files...)
	sort.Slice(m.Files, func(i, j int) bool { return m.Files[i].Path < m.Files[j].Path })
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, ManifestName), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ReadManifest reads and checks the shape of the manifest: a known format version, unique safe paths, a sha256 of
// the right form. It does not look at the other files; VerifyDir does.
func ReadManifest(dir string) (Manifest, error) {
	var m Manifest
	b, err := ReadCapped(filepath.Join(dir, ManifestName), MaxFileSize)
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", ManifestName, err)
	}
	if m.FormatVersion < 1 || m.FormatVersion > FormatVersion {
		return Manifest{}, fmt.Errorf("%s: format version %d is not one this program reads (up to %d)", ManifestName, m.FormatVersion, FormatVersion)
	}
	seen := map[string]bool{}
	for _, f := range m.Files {
		if f.Path != ProjectsName {
			if _, err := FilePage(f.Path); err != nil {
				return Manifest{}, err
			}
		}
		if err := f.checkMeta(); err != nil {
			return Manifest{}, err
		}
		if seen[f.Path] {
			return Manifest{}, fmt.Errorf("%s: %s is listed twice", ManifestName, f.Path)
		}
		seen[f.Path] = true
		if raw, err := hex.DecodeString(f.SHA256); err != nil || len(raw) != sha256.Size || f.SHA256 != strings.ToLower(f.SHA256) {
			return Manifest{}, fmt.Errorf("%s: %s has no valid sha256", ManifestName, f.Path)
		}
		if f.Size < 0 {
			return Manifest{}, fmt.Errorf("%s: %s has a negative size", ManifestName, f.Path)
		}
		if f.Size > MaxFileSize {
			return Manifest{}, fmt.Errorf("%s: %s is %d bytes, above the %d an export file may hold", ManifestName, f.Path, f.Size, MaxFileSize)
		}
	}
	return m, nil
}

// ReadCapped reads a file of at most max bytes and refuses a longer one, without reading more than max+1 bytes: a file
// that grew after it was measured cannot fill the memory.
func ReadCapped(file string, max int64) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("%s is longer than %d bytes", filepath.Base(file), max)
	}
	return b, nil
}

// VerifyDir compares the folder with its manifest and returns every difference at once, joined: a listed file that
// is missing or is not a regular file, one whose size or sha256 differs, and a file the manifest does not list.
// Symbolic links count as not regular, so a link cannot lead the reader out of the folder.
func VerifyDir(dir string, m Manifest) error {
	var errs []error
	listed := map[string]bool{ManifestName: true}
	for _, f := range m.Files {
		listed[f.Path] = true
		full := filepath.Join(dir, filepath.FromSlash(f.Path))
		info, err := os.Lstat(full)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: missing", f.Path))
			continue
		}
		if !info.Mode().IsRegular() {
			errs = append(errs, fmt.Errorf("%s: not a regular file", f.Path))
			continue
		}
		if info.Size() > MaxFileSize || info.Size() != f.Size {
			errs = append(errs, fmt.Errorf("%s: content differs from the manifest (sha256; size %d, listed %d)", f.Path, info.Size(), f.Size))
			continue
		}
		data, err := ReadCapped(full, f.Size)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f.Path, err))
			continue
		}
		if got := HashBytes(f.Path, data); got.Size != f.Size || got.SHA256 != f.SHA256 {
			errs = append(errs, fmt.Errorf("%s: content differs from the manifest (sha256)", f.Path))
		}
	}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); !listed[rel] && path.Clean(rel) == rel {
			errs = append(errs, fmt.Errorf("%s: not in the manifest", rel))
		}
		return nil
	})
	if err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
