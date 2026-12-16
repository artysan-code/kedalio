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

// rename is os.Rename; a test replaces it to break a replacement half way.
var rename = os.Rename

// swap puts each new file in place of the old one, in order, keeping the old one beside it as <name>.old. If any step
// fails, every file already moved is put back, so the folder holds the old pair or the new pair, never one of each.
// The old file is moved aside first rather than overwritten because Windows will not overwrite a running program but
// will rename it.
func swap(dir string, names []string, fresh map[string]string) error {
	type done struct{ dst, old string }
	var moved []done
	undo := func() {
		for i := len(moved) - 1; i >= 0; i-- {
			if _, err := os.Lstat(moved[i].old); err == nil {
				rename(moved[i].old, moved[i].dst)
			} else {
				os.Remove(moved[i].dst) // there was no old file: the folder had none before
			}
		}
	}
	for _, n := range names {
		dst := filepath.Join(dir, n)
		old := dst + ".old"
		os.Remove(old) // left by an earlier update that could not remove it (Windows)
		if err := rename(dst, old); err != nil && !errors.Is(err, os.ErrNotExist) {
			undo()
			return fmt.Errorf("cannot move %s aside: %w", n, err)
		}
		moved = append(moved, done{dst, old})
		if err := rename(fresh[n], dst); err != nil {
			undo()
			return fmt.Errorf("cannot put the new %s in place: %w", n, err)
		}
	}
	for _, m := range moved {
		os.Remove(m.old) // a running program on Windows stays; the next update sweeps it
	}
	return nil
}

// Sweep removes what an earlier update left in dir: aside files and unfinished work folders. Best effort.
func Sweep(dir, goos string) {
	for _, n := range Names(goos) {
		os.Remove(filepath.Join(dir, n+".old"))
	}
	if m, err := filepath.Glob(filepath.Join(dir, ".kedalio-update-*")); err == nil {
		for _, p := range m {
			os.RemoveAll(p)
		}
	}
}

// Install downloads release v for the platform, checks it and replaces the two programs in dir. Order: the checksum
// of the archive against SHA256SUMS, then unpacking (only the two files), then the new core run with -version, and only
// then the replacement. Anything before the replacement leaves dir as it was (apart from removed temporary files).
func (s Source) Install(ctx context.Context, v Version, dir, goos, goarch string) error {
	asset := AssetName(goos, goarch)
	names := Names(goos)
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
	return swap(dir, names, fresh)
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
	if inContainer() {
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

func inContainer() bool {
	for _, f := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(f); err == nil {
			return true
		}
	}
	return os.Getenv("KUBERNETES_SERVICE_HOST") != ""
}
