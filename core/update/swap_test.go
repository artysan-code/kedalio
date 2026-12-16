package update

import (
	"bufio"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newPair writes the two new files of a swap, beside dir, as an unpacked release would hold them.
func newPair(t *testing.T, dir string) map[string]string {
	t.Helper()
	fresh := map[string]string{}
	for _, n := range []string{"kedalio-core", "kedalio-restore"} {
		p := filepath.Join(dir, n+".new")
		if err := os.WriteFile(p, []byte("new "+n), 0o755); err != nil {
			t.Fatal(err)
		}
		fresh[n] = p
	}
	return fresh
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// crash is what a kill looks like from inside the process: it stops swap where it stands, with no undo.
type crash struct{}

func TestTwoInstallsAtOnceOnOneFolder(t *testing.T) {
	needUnix(t)
	a := tarGz(t, release("1.9.0")...)
	started, release := make(chan struct{}), make(chan struct{})
	src, _ := fakeSource(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/SHA256SUMS") {
			select {
			case started <- struct{}{}:
			default:
			}
			<-release // the first update is held here, with its work folder made
			w.Write([]byte(sumsOf("kedalio-linux-amd64.tar.gz", a)))
			return
		}
		w.Write(a)
	}))
	dir := folder(t)
	first := make(chan error, 1)
	go func() { first <- src.Install(ctx, v190, dir, "linux", "amd64") }()
	<-started

	err := src.Install(ctx, v190, dir, "linux", "amd64")
	if !errors.Is(err, ErrBusy) || !strings.Contains(err.Error(), "another update is running") {
		t.Fatalf("the second run: %v", err)
	}
	// the second run swept nothing of the first one's
	if m, _ := filepath.Glob(filepath.Join(dir, ".kedalio-update-*")); len(m) != 1 {
		t.Fatalf("the first run's work folder is gone: %v", m)
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatalf("the first run: %v", err)
	}
	if read(t, filepath.Join(dir, "kedalio-core")) != script("1.9.0") || left(dir) != "" {
		t.Errorf("the pair is not the new one, or leftovers: %q", left(dir))
	}
	// and the folder is free again
	if err := src.Install(ctx, v190, dir, "linux", "amd64"); err != nil {
		t.Errorf("after both: %v", err)
	}
}

func left(dir string) string { return strings.Join(leftovers(dir), ",") }

// TestLockHolder is the other process of TestALockLeftByAKilledProcessDoesNotBlock: it takes the lock, says so, waits.
func TestLockHolder(t *testing.T) {
	dir := os.Getenv("KEDALIO_TEST_LOCK_DIR")
	if dir == "" {
		t.Skip("only as a child of another test")
	}
	if _, err := lockFile(filepath.Join(dir, lockName)); err != nil {
		fmt.Println("error", err)
		return
	}
	fmt.Println("locked")
	time.Sleep(time.Minute)
}

func TestALockLeftByAKilledProcessDoesNotBlock(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestLockHolder$")
	cmd.Env = append(os.Environ(), "KEDALIO_TEST_LOCK_DIR="+dir)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	sc := bufio.NewScanner(out)
	for sc.Scan() && sc.Text() != "locked" {
	}
	if _, err := lockFile(filepath.Join(dir, lockName)); !errors.Is(err, ErrBusy) {
		t.Fatalf("while the holder lives: %v", err)
	}
	cmd.Process.Kill()
	cmd.Wait()
	release, err := lockFile(filepath.Join(dir, lockName))
	if err != nil {
		t.Fatalf("after the holder was killed: %v", err)
	}
	release()
}

func TestUndoRestoresWhatThisRunMovedWhenRestoreWasMissingAtTheStart(t *testing.T) {
	for _, aside := range []bool{false, true} {
		t.Run(fmt.Sprint("aside ", aside), func(t *testing.T) {
			dir := folder(t)
			os.Remove(filepath.Join(dir, "kedalio-restore"))
			fresh := newPair(t, dir)
			calls := 0
			old := rename
			t.Cleanup(func() { rename = old })
			rename = func(a, b string) error {
				calls++
				// the last rename of the run is the new restore going in; with no old restore nothing is moved aside for it
				if (aside && calls == 3) || (!aside && calls == 2) {
					return errors.New("disk said no")
				}
				return os.Rename(a, b)
			}
			if err := swap(dir, []string{"kedalio-core", "kedalio-restore"}, fresh, aside); err == nil {
				t.Fatal("no error")
			}
			if read(t, filepath.Join(dir, "kedalio-core")) != script("1.7.0") {
				t.Error("the old core is not back")
			}
			if exists(filepath.Join(dir, "kedalio-restore")) {
				t.Error("a restore appeared that was not there before")
			}
			if exists(filepath.Join(dir, pendingName)) || exists(filepath.Join(dir, "kedalio-core.old")) {
				t.Error("the marker or the old copy is left")
			}
		})
	}
}

// the undo must not be fooled by a copy that is gone: it works from what the run recorded
func TestUndoDoesNotRemoveTheFreshCoreWhenTheOldCopyWasTakenAway(t *testing.T) {
	dir := folder(t)
	fresh := newPair(t, dir)
	calls := 0
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(a, b string) error {
		calls++
		if calls == 2 { // restore going in
			os.Remove(filepath.Join(dir, "kedalio-core.old")) // what another run's sweep would have done
			return errors.New("disk said no")
		}
		return os.Rename(a, b)
	}
	if err := swap(dir, []string{"kedalio-core", "kedalio-restore"}, fresh, false); err == nil {
		t.Fatal("no error")
	}
	// the old core could not be put back, but the folder still has a core: the fresh one is not removed
	if !exists(filepath.Join(dir, "kedalio-core")) {
		t.Fatal("the folder has no core")
	}
}

func TestACrashAtAnyStepNeverLeavesNoCoreAndRunningAgainRepairs(t *testing.T) {
	names := []string{"kedalio-core", "kedalio-restore"}
	for _, aside := range []bool{false, true} {
		steps := map[bool]int{false: 2, true: 4}[aside]
		last := steps
		if !aside {
			last += 2 // a crash while the backup of each program is being made (links)
		}
		for k := 1; k <= last; k++ {
			t.Run(fmt.Sprintf("aside %v step %d", aside, k), func(t *testing.T) {
				dir := folder(t)
				fresh := newPair(t, dir)
				calls := 0
				oldRename, oldLink := rename, link
				t.Cleanup(func() { rename, link = oldRename, oldLink })
				if k <= steps {
					rename = func(a, b string) error {
						calls++
						if calls == k {
							panic(crash{})
						}
						return os.Rename(a, b)
					}
				} else {
					link = func(a, b string) error {
						calls++
						if calls == k-steps {
							panic(crash{})
						}
						return os.Link(a, b)
					}
				}
				func() {
					defer func() {
						if r := recover(); r != nil {
							if _, ok := r.(crash); !ok {
								panic(r)
							}
						}
					}()
					swap(dir, names, fresh, aside)
				}()
				rename, link = oldRename, oldLink
				// the next run: put back what is missing, sweep, swap again
				recoverMissing(dir, names)
				for _, n := range names {
					if !exists(filepath.Join(dir, n)) {
						t.Fatalf("%s is missing after recovery", n)
					}
				}
				if !Unfinished(dir, "linux") && read(t, filepath.Join(dir, "kedalio-core")) != script("1.7.0") {
					t.Fatal("a half pair that update would not repair")
				}
				sweep(dir, names)
				fresh = newPair(t, dir)
				if err := swap(dir, names, fresh, aside); err != nil {
					t.Fatal(err)
				}
				if read(t, filepath.Join(dir, "kedalio-core")) != "new kedalio-core" || read(t, filepath.Join(dir, "kedalio-restore")) != "new kedalio-restore" {
					t.Error("the pair is not the new one")
				}
				if l := left(dir); l != "" || Unfinished(dir, "linux") {
					t.Errorf("leftovers %q or still unfinished", l)
				}
			})
		}
	}
}

func TestACrashBetweenTheTwoRenamesIsReportedAsUnfinished(t *testing.T) {
	dir := folder(t)
	fresh := newPair(t, dir)
	calls := 0
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(a, b string) error {
		calls++
		if calls == 2 {
			panic(crash{})
		}
		return os.Rename(a, b)
	}
	func() {
		defer func() { recover() }()
		swap(dir, []string{"kedalio-core", "kedalio-restore"}, fresh, false)
	}()
	if read(t, filepath.Join(dir, "kedalio-core")) != "new kedalio-core" || read(t, filepath.Join(dir, "kedalio-restore")) != "old restore" {
		t.Fatal("not the half pair this test is about")
	}
	if !Unfinished(dir, "linux") {
		t.Error("update would say a half pair is up to date")
	}
}

func TestUnfinishedWhenAProgramIsMissing(t *testing.T) {
	dir := folder(t)
	if Unfinished(dir, "linux") {
		t.Error("a whole pair")
	}
	os.Remove(filepath.Join(dir, "kedalio-restore"))
	if !Unfinished(dir, "linux") {
		t.Error("restore is missing")
	}
}

func TestSweepNeverTakesTheOnlyCopyOfAProgram(t *testing.T) {
	for _, aside := range []string{".old", ".old-00000000000000000001"} {
		dir := folder(t)
		os.Rename(filepath.Join(dir, "kedalio-core"), filepath.Join(dir, "kedalio-core"+aside)) // a run killed after moving it aside
		names := []string{"kedalio-core", "kedalio-restore"}
		recoverMissing(dir, names)
		sweep(dir, names)
		if read(t, filepath.Join(dir, "kedalio-core")) != script("1.7.0") || left(dir) != "" {
			t.Errorf("%s: core not back, or leftovers %q", aside, left(dir))
		}
	}
}

func TestALockedAsideDoesNotBlockTheNextUpdate(t *testing.T) {
	dir := folder(t)
	// a `.old` that cannot be removed, as a running program's is on Windows: here, a folder that is not empty
	stuck := filepath.Join(dir, "kedalio-core.old")
	os.MkdirAll(filepath.Join(stuck, "x"), 0o755)
	fresh := newPair(t, dir)
	if err := swap(dir, []string{"kedalio-core", "kedalio-restore"}, fresh, true); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(dir, "kedalio-core")) != "new kedalio-core" {
		t.Error("not replaced")
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "kedalio-core.old-*")); len(m) != 0 {
		t.Errorf("an aside that could be removed was left: %v", m)
	}
}

func TestOutsideWindowsTheProgramIsNeverAbsent(t *testing.T) {
	needUnix(t)
	a := tarGz(t, release("1.9.0")...)
	src, _ := releaseServer(t, a, sumsOf("kedalio-linux-amd64.tar.gz", a))
	dir := folder(t)
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(from, to string) error {
		// a program is replaced by renaming over it, so while a program is being replaced it is there
		if strings.HasSuffix(from, ".new") && !exists(to) {
			t.Errorf("%s was absent when its replacement went in", filepath.Base(to))
		}
		return os.Rename(from, to)
	}
	if err := src.Install(ctx, v190, dir, "linux", "amd64"); err != nil {
		t.Fatal(err)
	}
}

// a run killed after it moved a program aside: the old copy is the only good one, whatever happens next
func TestInstallPutsBackAProgramALostRunLeftAside(t *testing.T) {
	needUnix(t)
	good := tarGz(t, release("1.9.0")...)
	for name, c := range map[string]struct {
		sums    string
		wantNew bool
	}{
		"install works":      {sumsOf("kedalio-linux-amd64.tar.gz", good), true},
		"install is refused": {strings.Repeat("0", 64) + "  kedalio-linux-amd64.tar.gz\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			src, _ := releaseServer(t, good, c.sums)
			dir := folder(t)
			os.Rename(filepath.Join(dir, "kedalio-core"), filepath.Join(dir, "kedalio-core.old"))
			err := src.Install(ctx, v190, dir, "linux", "amd64")
			if (err == nil) != c.wantNew {
				t.Fatalf("err %v", err)
			}
			want := script("1.7.0")
			if c.wantNew {
				want = script("1.9.0")
			}
			if read(t, filepath.Join(dir, "kedalio-core")) != want || left(dir) != "" {
				t.Errorf("core is not %q or leftovers %q", want, left(dir))
			}
		})
	}
}

func TestTheNewestOldCopyIsPutBackWhateverTheFolderIsCalled(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "bin[1]")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "kedalio-core")
	now := time.Now()
	for name, at := range map[string]time.Time{".old-00000000000000000001": now.Add(-time.Hour), ".old": now} {
		os.WriteFile(dst+name, []byte(name), 0o755)
		os.Chtimes(dst+name, at, at)
	}
	recoverMissing(dir, []string{"kedalio-core"})
	if b, _ := os.ReadFile(dst); string(b) != ".old" {
		t.Errorf("put back %q, want the newest copy", b)
	}
	sweep(dir, []string{"kedalio-core"})
	if left := asides(dst); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestAnUndoThatCannotPutAProgramBackKeepsTheMarker(t *testing.T) {
	dir := t.TempDir()
	fresh := map[string]string{}
	names := []string{"kedalio-core", "kedalio-restore"}
	for _, n := range names {
		os.WriteFile(filepath.Join(dir, n), []byte("old"), 0o755)
		fresh[n] = filepath.Join(dir, "new-"+n)
		os.WriteFile(fresh[n], []byte("new"), 0o755)
	}
	was := rename
	t.Cleanup(func() { rename = was })
	calls := 0
	rename = func(a, b string) error {
		if calls++; calls > 1 { // the core goes in, then nothing moves any more
			return errors.New("broken")
		}
		return was(a, b)
	}
	if err := swap(dir, names, fresh, false); err == nil {
		t.Fatal("no error")
	}
	if !Unfinished(dir, "linux") {
		t.Error("a mixed pair was left without its marker")
	}
}
