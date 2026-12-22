package update

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// maxBinary bounds what one file may grow to when unpacked, so that a small hostile archive cannot fill the disk.
var maxBinary int64 = 200 << 20

// Names are the two programs a release carries and an update replaces, for the platform.
func Names(goos string) []string {
	if goos == "windows" {
		return []string{"kedalio-core.exe", "kedalio-restore.exe"}
	}
	return []string{"kedalio-core", "kedalio-restore"}
}

// AssetName is the archive of a platform in a release.
func AssetName(goos, goarch string) string {
	if goos == "windows" {
		return "kedalio-" + goos + "-" + goarch + ".zip"
	}
	return "kedalio-" + goos + "-" + goarch + ".tar.gz"
}

// extract writes, into dir, the two wanted programs of an archive and nothing else. A path inside the archive is
// only compared with the two names (by its last element) and never used to make a file: the output names are ours.
// A name that appears twice, or is not a plain file, is refused.
func extract(archive, dir, asset string, names []string) (map[string]string, error) {
	out := map[string]string{}
	take := func(entry string, r io.Reader) error {
		base := path.Base(strings.ReplaceAll(entry, `\`, "/"))
		for _, n := range names {
			if base != n {
				continue
			}
			if _, dup := out[n]; dup {
				return fmt.Errorf("%s holds %s twice", asset, n)
			}
			dst := filepath.Join(dir, n+".new")
			f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
			if err != nil {
				return err
			}
			err = copyLimited(f, r, maxBinary)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return fmt.Errorf("%s in %s: %w", n, asset, err)
			}
			out[n] = dst
		}
		return nil
	}
	if strings.HasSuffix(asset, ".zip") {
		zr, err := zip.OpenReader(archive)
		if err != nil {
			return nil, fmt.Errorf("cannot read %s: %w", asset, err)
		}
		defer zr.Close()
		for _, e := range zr.File {
			if !e.Mode().IsRegular() {
				continue
			}
			r, err := e.Open()
			if err != nil {
				return nil, err
			}
			err = take(e.Name, r)
			r.Close()
			if err != nil {
				return nil, err
			}
		}
	} else {
		f, err := os.Open(archive)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, fmt.Errorf("cannot read %s: %w", asset, err)
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("cannot read %s: %w", asset, err)
			}
			if h.Typeflag != tar.TypeReg {
				continue
			}
			if err := take(h.Name, tr); err != nil {
				return nil, err
			}
		}
	}
	for _, n := range names {
		if _, ok := out[n]; !ok {
			return nil, fmt.Errorf("%s has no %s; nothing was installed", asset, n)
		}
	}
	return out, nil
}

const (
	// lockName is the file the update lock is taken on; it stays in the folder, empty.
	lockName = ".kedalio-update.lock"
	// pendingName is written before the first program is touched and removed when the pair is whole again. A crash
	// (power cut, kill) between the two replacements leaves it, which is how the next `update` knows to repair.
	pendingName = ".kedalio-update.pending"
)

// ErrBusy is what an update says when another one holds the folder.
var ErrBusy = errors.New("another update is running in this folder; nothing was changed")

// rename, link and copyFile are the moves of swap; a test replaces them to break a replacement half way.
var (
	rename   = os.Rename
	link     = os.Link
	copyFile = copyPlain
)

func copyPlain(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fi.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
	}
	return err
}

// move is one program of the pair as this run changed it: what it recorded, so that undoing never depends on looking at
// the disk again.
type move struct {
	dst, old string
	hadOld   bool // dst existed, and old is its copy (a link or a second name on Windows)
	placed   bool // the new file is at dst
}

// swap puts each new file in place of the old one, in order. The folder holds the old pair or the new pair when it
// returns, never one of each: if any step fails, what this run did is undone from its own record.
//
// Outside Windows the new file is renamed straight over the old one, which is atomic, so the program is never absent;
// the old one is kept beside it as <name>.old (a hard link, or a copy where links are not possible) until the whole pair
// is in. On Windows a running program cannot be overwritten but can be renamed, so the old one is moved aside instead
// (aside), and the aside file of a program that is still running stays until a later update sweeps it.
//
// A power cut or kill between the two replacements can leave the new kedalio-core beside the old kedalio-restore (each
// rename is atomic, the pair is not); the pending marker says so and running `update` again completes the pair.
func swap(dir string, names []string, fresh map[string]string, aside bool) error {
	pending := filepath.Join(dir, pendingName)
	if err := os.WriteFile(pending, []byte("update in progress\n"), 0o600); err != nil {
		return fmt.Errorf("cannot write in %s: %w", dir, err)
	}
	var moved []*move
	undo := func() {
		whole := true
		for i := len(moved) - 1; i >= 0; i-- {
			m := moved[i]
			switch {
			case m.hadOld && (aside || m.placed):
				if rename(m.old, m.dst) != nil { // back over the new file (or into the gap Windows left)
					whole = false
				}
			case m.hadOld:
				os.Remove(m.old) // the old file never left dst
			case m.placed:
				os.Remove(m.dst) // there was no old file at the start of this run
			}
		}
		if whole { // else the marker stays, so that the next `update` mends the pair
			os.Remove(pending)
		}
	}
	for _, n := range names {
		m := &move{dst: filepath.Join(dir, n)}
		m.old = freeAside(m.dst)
		_, statErr := os.Lstat(m.dst)
		m.hadOld = statErr == nil
		switch {
		case !m.hadOld:
		case aside:
			if err := rename(m.dst, m.old); err != nil {
				undo()
				return fmt.Errorf("cannot move %s aside: %w", n, err)
			}
		default:
			if err := link(m.dst, m.old); err != nil {
				os.Remove(m.old)
				if err := copyFile(m.dst, m.old); err != nil {
					undo()
					return fmt.Errorf("cannot keep a copy of %s: %w", n, err)
				}
			}
		}
		moved = append(moved, m)
		if err := rename(fresh[n], m.dst); err != nil {
			undo()
			return fmt.Errorf("cannot put the new %s in place: %w", n, err)
		}
		m.placed = true
	}
	for _, m := range moved {
		os.Remove(m.old) // a running program on Windows stays; the next update sweeps it
	}
	os.Remove(pending)
	return nil
}

// freeAside is the name to keep dst's old file under: <dst>.old, or on Windows, when a stale one of those is still held
// open by a running program and cannot be removed, a name of its own.
func freeAside(dst string) string {
	old := dst + ".old"
	if err := os.Remove(old); err == nil || errors.Is(err, os.ErrNotExist) {
		return old
	}
	return fmt.Sprintf("%s.old-%020d", dst, time.Now().UnixNano())
}

// asides lists the old copies of a program, <dst>.old and <dst>.old-*, the most recently installed last. The folder is
// listed and not globbed: its own name may hold characters a pattern reads.
func asides(dst string) []string {
	type copyOf struct {
		path string
		at   time.Time
	}
	var found []copyOf
	base := filepath.Base(dst) + ".old"
	entries, _ := os.ReadDir(filepath.Dir(dst))
	for _, e := range entries {
		if e.Name() != base && !strings.HasPrefix(e.Name(), base+"-") {
			continue
		}
		if fi, err := e.Info(); err == nil {
			found = append(found, copyOf{filepath.Join(filepath.Dir(dst), e.Name()), fi.ModTime()})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].at.Before(found[j].at) })
	out := make([]string, len(found))
	for i, f := range found {
		out[i] = f.path
	}
	return out
}

// recoverMissing puts a program back from its old copy when the program is gone: a run that was killed after moving it
// aside. It must come before anything is swept, because that copy is then the only good one.
func recoverMissing(dir string, names []string) {
	for _, n := range names {
		dst := filepath.Join(dir, n)
		if _, err := os.Lstat(dst); err == nil {
			continue
		}
		if a := asides(dst); len(a) > 0 {
			rename(a[len(a)-1], dst) // the newest is last
		}
	}
}

// sweep removes what an earlier update left in dir: old copies of programs that are there, and unfinished work
// folders. The caller holds the lock and has run recoverMissing, so nobody's only good copy is among them.
func sweep(dir string, names []string) {
	for _, n := range names {
		dst := filepath.Join(dir, n)
		if _, err := os.Lstat(dst); err != nil {
			continue // not there: whatever is left of it stays
		}
		for _, a := range asides(dst) {
			os.Remove(a)
		}
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".kedalio-update-") {
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

// Unfinished says that dir holds the trace of an update that did not finish, or lacks one of the two programs, so that
// `update` has work to do even when kedalio-core is already the latest release.
func Unfinished(dir, goos string) bool {
	if _, err := os.Lstat(filepath.Join(dir, pendingName)); err == nil {
		return true
	}
	for _, n := range Names(goos) {
		if _, err := os.Lstat(filepath.Join(dir, n)); err != nil {
			return true
		}
	}
	return false
}

// Install downloads release v for the platform, checks it and replaces the two programs in dir. One update at a time
// per folder: the lock is taken first and held to the end, over the sweep as well, and a second run gets ErrBusy and
// changes nothing. Order: put back a program a killed run left aside, sweep, the checksum of the archive against
// SHA256SUMS, unpacking (only the two files), the new core run with -version, and only then the replacement. Anything
// before the replacement leaves dir as it was (apart from removed temporary files).
func (s Source) Install(ctx context.Context, v Version, dir, goos, goarch string) error {
	asset := AssetName(goos, goarch)
	names := Names(goos)
	unlock, err := lockFile(filepath.Join(dir, lockName))
	if err != nil {
		if errors.Is(err, ErrBusy) {
			return err
		}
		return fmt.Errorf("cannot write in %s: %w", dir, err)
	}
	defer unlock()
	recoverMissing(dir, names)
	sweep(dir, names)
	work, err := os.MkdirTemp(dir, ".kedalio-update-")
	if err != nil {
		return fmt.Errorf("cannot write in %s: %w", dir, err)
	}
	defer os.RemoveAll(work)
	arch := filepath.Join(work, "archive")
	f, err := os.OpenFile(arch, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	err = s.download(ctx, v, asset, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	fresh, err := extract(arch, work, asset, names)
	if err != nil {
		return err
	}
	vctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(vctx, fresh[names[0]], "-version").Output()
	if want := "kedalio-core " + v.String(); err != nil || strings.TrimSpace(string(out)) != want {
		return fmt.Errorf("the downloaded %s did not report %q (got %q, %v); nothing was installed", names[0], want, strings.TrimSpace(string(out)), err)
	}
	// the new files must be on the same file system as the old ones for rename to be atomic: they are, in dir's own folder
	return swap(dir, names, fresh, goos == "windows")
}

// Where says why an update cannot be done to the program at exe, or "" when it can. The commands to print instead
// come from Instead.
type Where int

const (
	// Replaceable: a plain install in a folder the user owns.
	Replaceable Where = iota
	// InContainer: inside a container; the image is what changes.
	InContainer
	// FromPackage: a path a package manager owns.
	FromPackage
	// ReadOnly: the folder cannot be written.
	ReadOnly
)

// Locate decides, from the resolved path of the running program, whether this install may replace itself.
func Locate(exe, goos string) Where {
	if Contained() {
		return InContainer
	}
	p := filepath.ToSlash(exe)
	for _, bad := range []string{"/Cellar/", "/nix/store/", "/snap/", "/WindowsApps/"} {
		if strings.Contains(p, bad) {
			return FromPackage
		}
	}
	if goos != "windows" {
		for _, pre := range []string{"/usr/bin/", "/usr/sbin/", "/bin/", "/sbin/", "/usr/lib/", "/usr/libexec/"} {
			if strings.HasPrefix(p, pre) {
				return FromPackage
			}
		}
	}
	probe, err := os.CreateTemp(filepath.Dir(exe), ".kedalio-update-probe-")
	if err != nil {
		return ReadOnly
	}
	probe.Close()
	os.Remove(probe.Name())
	return Replaceable
}

// Contained is whether this process runs in a container.
func Contained() bool {
	for _, f := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(f); err == nil {
			return true
		}
	}
	return os.Getenv("KUBERNETES_SERVICE_HOST") != ""
}
