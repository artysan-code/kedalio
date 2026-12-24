package db

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ncruces/go-sqlite3/util/vfsutil"
	"github.com/ncruces/go-sqlite3/vfs"
	"github.com/ncruces/go-sqlite3/vfs/adiantum"
)

// forgetful is a disk that keeps, of each file, only what was there at its last sync: what a machine may find when the
// power goes. A real disk loses the last seconds of what was not synced; this one loses all of it, every time.
type forgetful struct {
	vfs.VFS
	mu   sync.Mutex
	safe map[string][]byte
}

func (d *forgetful) keep(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.safe[path] = b
	return nil
}

func (d *forgetful) OpenFilename(name *vfs.Filename, flags vfs.OpenFlag) (vfs.File, vfs.OpenFlag, error) {
	f, out, err := vfsutil.WrapOpenFilename(d.VFS, name, flags)
	if err != nil || name == nil {
		return f, out, err
	}
	path := name.String()
	d.mu.Lock()
	_, known := d.safe[path]
	d.mu.Unlock()
	if !known {
		if err := d.keep(path); err != nil {
			f.Close()
			return nil, out, err
		}
	}
	return &forgetfulFile{f, path, d}, out, nil
}

func (d *forgetful) Delete(name string, syncDir bool) error {
	d.mu.Lock()
	delete(d.safe, name)
	d.mu.Unlock()
	return d.VFS.Delete(name, syncDir)
}

// cut writes in dir the files as they were at their last sync.
func (d *forgetful) cut(t *testing.T, dir string) {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	for path, b := range d.safe {
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(path)), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

type forgetfulFile struct {
	vfs.File
	path string
	disk *forgetful
}

func (f *forgetfulFile) SharedMemory() vfs.SharedMemory { return vfsutil.WrapSharedMemory(f.File) }

func (f *forgetfulFile) Sync(flags vfs.SyncFlag) error {
	if err := f.File.Sync(flags); err != nil {
		return err
	}
	return f.disk.keep(f.path)
}

// What the program said was saved is saved: a commit that returned is there after the power went, checkpoint or not.
func TestACommitSurvivesAPowerCut(t *testing.T) {
	disk := &forgetful{VFS: vfs.Find(""), safe: map[string][]byte{}}
	vfs.Register("adiantum", adiantum.Wrap(disk, nil))
	defer vfs.Register("adiantum", adiantum.Wrap(vfs.Find(""), nil))
	key := make([]byte, 32)
	dir := t.TempDir()
	d, err := OpenEncrypted(filepath.Join(dir, "core.db"), key)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec("create table t (n integer primary key, body text)"); err != nil {
		t.Fatal(err)
	}
	const saved = 40
	for n := range saved {
		if _, err := d.Exec("insert into t values (?, hex(randomblob(400)))", n); err != nil {
			t.Fatal(err)
		}
		if n == saved/2 { // what moves the log into the file must not lose what comes after it
			if _, err := d.Exec("pragma wal_checkpoint(truncate)"); err != nil {
				t.Fatal(err)
			}
		}
	}
	after := t.TempDir()
	disk.cut(t, after)
	d2, err := OpenEncrypted(filepath.Join(after, "core.db"), key)
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Close()
	var n int
	if err := d2.QueryRow("select count(*) from t").Scan(&n); err != nil {
		t.Fatalf("%d rows were saved, after the power cut: %v", saved, err)
	}
	if n != saved {
		t.Errorf("%d rows were saved, %d are there after the power cut", saved, n)
	}
}
