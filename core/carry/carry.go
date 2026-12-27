// Package carry moves a whole memory to another computer: one package with the database and its key, counted on both
// sides.
package carry

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"kedalio/core/db"
	"kedalio/core/instance"
	"kedalio/core/vault"
)

// carryFormat is the version of the package Pack writes; Unpack refuses one it does not know.
const carryFormat = 1

// Manifest is the first file of a package: what is in it, so that the other side can say that nothing is missing.
type Manifest struct {
	Format  int       `json:"format"`
	Version string    `json:"version"`
	Made    time.Time `json:"made"`
	// Rows is how many rows each table has.
	Rows map[string]int64 `json:"rows"`
	// Sum is the sha256 of each file.
	Sum map[string]string `json:"sha256"`
}

// Total is the rows of all tables.
func (m Manifest) Total() (n int64) {
	for _, c := range m.Rows {
		n += c
	}
	return n
}

func openKey(data string) ([]byte, error) {
	raw, err := vault.HostKey(data, false)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, fmt.Errorf("%s has no key file (kek)", data)
	}
	return vault.DatabaseKey(raw)
}

// countRows counts every table, SQLite's own and the search index's shadow tables included: what is there is counted,
// not what this version knows.
func countRows(ctx context.Context, d *sql.DB) (map[string]int64, error) {
	rows, err := d.QueryContext(ctx, "select name from sqlite_schema where type = 'table'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, n := range names {
		var c int64
		if err := d.QueryRowContext(ctx, `select count(*) from "`+strings.ReplaceAll(n, `"`, `""`)+`"`).Scan(&c); err != nil {
			return nil, fmt.Errorf("table %s: %w", n, err)
		}
		out[n] = c
	}
	return out, nil
}

// Pack writes the whole memory of a data folder to w as one tar: the database as it is at this moment (a core may be
// writing), the key that opens it, and a manifest. Everything goes: revisions, documents, passkeys, connected apps.
// The key is inside, so whoever has the package has the memory.
func Pack(ctx context.Context, data, version string, w io.Writer) (Manifest, error) {
	m := Manifest{Format: carryFormat, Version: version, Made: time.Now().UTC().Truncate(time.Second)}
	key, err := openKey(data)
	if err != nil {
		return m, err
	}
	src := filepath.Join(data, "core.db")
	if _, err := os.Stat(src); err != nil {
		return m, err
	}
	d, err := db.OpenEncrypted(src, key)
	if err != nil {
		return m, err
	}
	defer d.Close()

	sweep(data)
	// in the data folder: the copy is as private as the database, and /tmp may be small or shared
	tmp, err := os.MkdirTemp(data, ".pack-")
	if err != nil {
		return m, err
	}
	defer os.RemoveAll(tmp)
	snap, err := db.Backup(ctx, d, tmp, key, time.Now())
	if err != nil {
		return m, err
	}
	// counted in the copy and not in the database, which may have changed since
	cp, err := db.OpenEncrypted(snap, key)
	if err != nil {
		return m, err
	}
	m.Rows, err = countRows(ctx, cp)
	if cerr := cp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return m, err
	}
	sum, size, err := sumFile(snap)
	if err != nil {
		return m, err
	}
	// the key travels as the file holds it, read back through the vault so that a broken one is found here
	kek, err := os.ReadFile(filepath.Join(data, "kek"))
	if err != nil {
		return m, err
	}
	k := sha256.Sum256(kek)
	m.Sum = map[string]string{"core.db": sum, "kek": hex.EncodeToString(k[:])}
	head, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return m, err
	}

	t := tar.NewWriter(w)
	put := func(name string, size int64, r io.Reader) error {
		if err := t.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: size, ModTime: m.Made}); err != nil {
			return err
		}
		_, err := io.Copy(t, r)
		return err
	}
	if err := put("manifest.json", int64(len(head)), bytes.NewReader(head)); err != nil {
		return m, err
	}
	if err := put("kek", int64(len(kek)), bytes.NewReader(kek)); err != nil {
		return m, err
	}
	f, err := os.Open(snap)
	if err != nil {
		return m, err
	}
	defer f.Close()
	if err := put("core.db", size, f); err != nil {
		return m, err
	}
	return m, t.Close()
}

func sumFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// workDir is the name of a folder Pack and Unpack work in; leftoverAge is when one is surely no run's any more.
var workDir = regexp.MustCompile(`^\.(pack|unpack)-[0-9]+$`)

const leftoverAge = 24 * time.Hour

// sweep removes the work folders a killed run left: each may hold a whole copy of the memory. A link is not a folder here,
// so it is never followed.
func sweep(data string) {
	entries, _ := os.ReadDir(data)
	for _, e := range entries {
		if !e.IsDir() || !workDir.MatchString(e.Name()) {
			continue
		}
		if i, err := e.Info(); err == nil && time.Since(i.ModTime()) > leftoverAge {
			os.RemoveAll(filepath.Join(data, e.Name()))
		}
	}
}

// ErrNotEmpty: Unpack never writes over a memory.
var ErrNotEmpty = errors.New("there is already a memory in this folder, or what is left of one (core.db, kek, core.db-wal, core.db-shm, core.db-journal): nothing was changed")

// Unpack puts a package into a data folder that has no memory yet, after checking all of it: the sums, that the key
// opens the database, that every table has its rows. Until the last check nothing has its final name.
func Unpack(ctx context.Context, r io.Reader, data string) (Manifest, error) {
	var m Manifest
	if err := empty(data); err != nil {
		return m, err
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return m, err
	}
	sweep(data)
	tmp, err := os.MkdirTemp(data, ".unpack-")
	if err != nil {
		return m, err
	}
	defer os.RemoveAll(tmp)

	got := map[string]string{}
	t := tar.NewReader(r)
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return m, fmt.Errorf("this is not a whole package: %w", err)
		}
		if h.Name == "manifest.json" {
			if err := json.NewDecoder(io.LimitReader(t, 1<<20)).Decode(&m); err != nil {
				return m, fmt.Errorf("the package's manifest: %w", err)
			}
			if m.Format != carryFormat {
				return m, fmt.Errorf("the package has format %d, this version reads %d: update kedalio-core", m.Format, carryFormat)
			}
			continue
		}
		// only the names Pack writes: a name from a file is never a path
		if !slices.Contains([]string{"core.db", "kek"}, h.Name) || h.Typeflag != tar.TypeReg || got[h.Name] != "" {
			return m, fmt.Errorf("the package holds %q, which does not belong there", h.Name)
		}
		f, err := os.OpenFile(filepath.Join(tmp, h.Name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return m, err
		}
		sum := sha256.New()
		_, err = io.Copy(io.MultiWriter(f, sum), t)
		if err == nil {
			err = f.Sync()
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return m, fmt.Errorf("this is not a whole package: %w", err)
		}
		got[h.Name] = hex.EncodeToString(sum.Sum(nil))
	}
	for _, name := range []string{"core.db", "kek"} {
		if got[name] == "" || got[name] != m.Sum[name] {
			return m, fmt.Errorf("%s is missing or damaged in the package: nothing was changed", name)
		}
	}
	if err := whole(ctx, tmp, m); err != nil {
		return m, fmt.Errorf("%w: nothing was changed", err)
	}

	// neither takes the place of a file that is there: a core may have started in this folder meanwhile, and its
	// database would be pulled from under it
	// the database first: a crash between the two leaves a core that asks for the recovery code, where a key alone would
	// make an empty memory under it
	db1 := filepath.Join(data, "core.db")
	ours, err := os.Stat(filepath.Join(tmp, "core.db"))
	if err != nil {
		return m, err
	}
	os.SameFile(ours, ours) // Windows reads a file's identity from its path, which is about to change
	placing("core.db")
	if err := place(filepath.Join(tmp, "core.db"), db1); err != nil {
		return m, err
	}
	placing("kek")
	if err := place(filepath.Join(tmp, "kek"), filepath.Join(data, "kek")); err != nil {
		// taken back so that the next try does not refuse, and only if it is still the file of this run
		if there, serr := os.Lstat(db1); serr == nil && os.SameFile(ours, there) {
			os.Remove(db1)
		}
		return m, err
	}
	placed()
	// a Ctrl-C here would call a whole copy broken
	if err := whole(context.WithoutCancel(ctx), data, m); err != nil {
		return m, fmt.Errorf("the copy in %s is not whole, keep the old one, and take core.db and kek out of there before you try again: %w", data, err)
	}
	return m, nil
}

// placed runs between the files taking their names and their last count: a test spoils them there.
var placed = func() {}

// placing runs before a file takes its name: a test stands for a core that starts there.
var placing = func(string) {}

// whole opens the memory in dir with its key and counts it against the package's manifest.
func whole(ctx context.Context, dir string, m Manifest) error {
	key, err := openKey(dir)
	if err != nil {
		return err
	}
	d, err := db.OpenEncrypted(filepath.Join(dir, "core.db"), key)
	if err != nil {
		return err
	}
	rows, err := countRows(ctx, d)
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	for name, n := range m.Rows {
		if rows[name] != n {
			return fmt.Errorf("table %s has %d rows of %d", name, rows[name], n)
		}
	}
	return nil
}

// place gives a file its final name, unless there is one of that name.
func place(from, to string) error {
	err := os.Link(from, to)
	switch {
	case errors.Is(err, os.ErrExist):
		return ErrNotEmpty
	case err != nil: // a disk without hard links
		if _, serr := os.Lstat(to); serr == nil {
			return ErrNotEmpty
		}
		return os.Rename(from, to)
	}
	return nil
}

// empty refuses a folder with a memory or the rest of one: SQLite would play an old core.db-wal into the new database,
// and the copies of a lost memory would be rotated away by the new one's, its recovery code passing for the new one's.
func empty(data string) error {
	for _, name := range []string{"core.db", "kek", "core.db-wal", "core.db-shm", "core.db-journal"} {
		if _, err := os.Lstat(filepath.Join(data, name)); err == nil {
			return ErrNotEmpty
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	var left []string
	// «backups» is where a server's copies go (compose.yaml)
	for _, dir := range []string{instance.OwnBackupsDir, db.FallbackCopyDirName, "backups"} {
		copies, err := db.Copies(filepath.Join(data, dir))
		if err != nil {
			return err
		}
		if len(copies) > 0 {
			left = append(left, "copies in "+dir+"/")
		}
	}
	if _, err := os.Lstat(filepath.Join(data, "first-run.txt")); err == nil {
		left = append(left, "first-run.txt")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(left) > 0 {
		return fmt.Errorf("%s still holds what is left of a memory (%s): use another folder, or move them out first; nothing was changed",
			data, strings.Join(left, ", "))
	}
	return nil
}
