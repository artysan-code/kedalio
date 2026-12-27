package vault

import (
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// The database is encrypted with a key derived from the instance key (the KEK), not from a data key: a database made
// before 1.0 keeps its data key inside (data_keys), which can only be unwrapped after the database is open. The KEK is the one
// key that lives outside it (a file, or the recovery code the owner types), which makes it the only possible root. The
// two uses are kept apart by deriving the database key with its own label: it never equals the key that wraps the data
// key.

// DatabaseKey is the 32-byte key that encrypts the database file, derived from the instance key.
func DatabaseKey(kek []byte) ([]byte, error) {
	if len(kek) != keyBytes {
		return nil, errors.New("not an instance key")
	}
	return hkdf.Key(sha256.New, kek, nil, "kedalio database key v1", keyBytes)
}

// KeyFromCode is the instance key a recovery code gives back; false when the text is not a recovery code.
func KeyFromCode(code string) ([]byte, bool) {
	raw := fromRecoveryCode(code)
	return raw, raw != nil
}

// HostKey is the instance key kept in dir, needed before the database that it unlocks can be opened. With none there and
// create set, a new one is made (the first start of an instance); with none and create unset, nil: the database already
// has an instance and waits for its recovery code. Open then finds the file and adopts it. Processes started together
// all get the same key: the first published one.
func HostKey(dir string, create bool) ([]byte, error) {
	path := filepath.Join(dir, "kek")
	raw, err := readKey(path)
	switch {
	case !errors.Is(err, os.ErrNotExist):
		return raw, err
	case !create:
		return nil, nil
	}
	if err := publishKey(path, random(keyBytes)); err != nil {
		return nil, err
	}
	return readKey(path) // ours or a sibling's: whichever got there first
}

func readKey(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) != keyBytes {
		return nil, fmt.Errorf("%s is not a key of %d bytes", path, keyBytes)
	}
	return raw, nil
}

var linkKey = os.Link

// publishKey puts raw at path unless a key is there already, which it leaves alone. The file appears complete or not at
// all: it is written aside and then given its name by a hard link, which never overwrites.
func publishKey(path string, raw []byte) error {
	tmp, err := tempKey(path, raw)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	err = linkKey(tmp, path)
	if err == nil || errors.Is(err, os.ErrExist) {
		return nil
	}
	return renameKeyLocked(tmp, path)
}

// renameKeyLocked is publishKey where there are no hard links (FAT, exFAT, some network shares): a rename would
// overwrite, so only who holds the lock file does it, and only while there is no key.
func renameKeyLocked(tmp, path string) error {
	lock := path + ".lock"
	const patience = 5 * time.Second
	start := time.Now()
	for wait := time.Millisecond; ; wait = min(2*wait, 100*time.Millisecond) {
		f, err := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			f.Close()
			defer os.Remove(lock)
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return os.Rename(tmp, path)
		}
		if _, serr := os.Lstat(path); serr == nil {
			return nil
		}
		// never taken over: two doing that at once could end with two keys. A file being removed answers «access denied»
		// on Windows, so any error is tried again for a while.
		if wait == 100*time.Millisecond {
			// the loop's own time bounds it too: the lock's may be in the future
			if i, serr := os.Stat(lock); serr != nil || time.Since(i.ModTime()) > patience || time.Since(start) > patience {
				return fmt.Errorf("the key cannot be made, remove %s if no Kedalio is starting: %w", lock, err)
			}
		}
		time.Sleep(wait)
	}
}

// tempKey writes a key to a new file beside path that only the owner reads, flushed to disk before anything relies on
// it: the database is encrypted under it, so a key lost to a power cut loses the instance.
func tempKey(path string, raw []byte) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".new-*")
	if err != nil {
		return "", err
	}
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// replaceKey swaps the key file whole, so a crash leaves the old key or the new, never half of one.
func replaceKey(path string, raw []byte) error {
	tmp, err := tempKey(path, raw)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
