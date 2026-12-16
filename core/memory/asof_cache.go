package memory

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// AsOfCache keeps the last snapshots (at most two), so a session that asks several questions of the same past day pays
// the build once. One build serves every request that asks for it at the same time; an entry is dropped after it has been
// idle for Idle (10 minutes), or has lived MaxAge (an hour), and its file is deleted then. A redaction or a stamp made by
// any process of this release rebuilds a snapshot at once (the epoch table); one made by a process of 1.7.0, which does not
// bump the epoch, is seen only when the entry's MaxAge ends. The files of an earlier run are deleted by the sweep that
// each build makes, once they are older than MaxAge plus ten minutes (a younger one may be another process's).
type AsOfCache struct {
	dir   string
	build AsOfBuild
	// Idle and MaxAge are the lifetimes above; tests shorten them.
	Idle, MaxAge time.Duration
	// Keep is how many snapshots stay at once (2).
	Keep int

	mu      sync.Mutex
	entries []*asofEntry
	// builds limits the snapshots built at once: each reads the whole history and holds a database open
	builds chan struct{}
}

type asofKey struct {
	day, zone string
	// state is what the snapshot was made from: for a day long past only the history (redactions, stamps) can change it,
	// for today every write can
	epoch uint64
	state dbState
}

type asofEntry struct {
	key   asofKey
	file  string
	ready chan struct{}
	snap  *Snapshot
	err   error

	born  time.Time
	used  time.Time
	refs  int
	dead  bool
	timer *time.Timer
}

// NewAsOfCache makes the cache for the snapshots under the data folder. Nothing is created on disk until a snapshot is
// built: the folder is made then, and the files an earlier run left are swept.
func NewAsOfCache(data string, b AsOfBuild) (*AsOfCache, error) {
	return &AsOfCache{dir: asofDir(data), build: b, Idle: 10 * time.Minute, MaxAge: time.Hour, Keep: 2, builds: make(chan struct{}, 2)}, nil
}

// sweepStale deletes the files of an earlier run. A file younger than MaxAge plus a margin may be a live one of another
// process sharing the folder, so it stays; the next sweep (each build makes one) takes it when it is old enough.
func (c *AsOfCache) sweepStale() {
	c.mu.Lock()
	mine := map[string]bool{}
	for _, e := range c.entries {
		mine[e.file] = true
	}
	c.mu.Unlock()
	files, _ := filepath.Glob(filepath.Join(c.dir, "asof-*"))
	for _, f := range files {
		base := f
		for _, suffix := range []string{"-wal", "-shm"} {
			base = strings.TrimSuffix(base, suffix)
		}
		if mine[base] {
			continue
		}
		if st, err := os.Stat(f); err == nil && time.Since(st.ModTime()) > c.MaxAge+10*time.Minute {
			os.Remove(f)
		}
	}
}

// Files is the snapshot files that exist now: what the tests and the owner can check is gone after an eviction.
func (c *AsOfCache) Files() []string {
	m, _ := filepath.Glob(filepath.Join(c.dir, "*.db"))
	return m
}

// Get is the snapshot of src at the end of day in zone, built if no usable one is kept, and the function that gives it
// back: the snapshot is not deleted while it is out. now is the clock a future day is judged by.
func (c *AsOfCache) Get(ctx context.Context, src *Store, day string, zone *time.Location, now time.Time) (*Snapshot, func(), error) {
	end, err := AsOfEnd(day, zone, now)
	if err != nil {
		return nil, nil, err
	}
	if now.IsZero() {
		now = time.Now()
	}
	key := asofKey{day: day, zone: zone.String()}
	if n, err := src.epoch(ctx); err == nil {
		key.epoch = n
	} else {
		// the epoch cannot be read: a state that never repeats, so nothing is served from a cache on a doubt
		key.state.doubt = uint64(time.Now().UnixNano())
	}
	if end.After(now) {
		key.state = src.graphStamp(ctx)
	}
	c.mu.Lock()
	var e *asofEntry
	for _, x := range slices.Clone(c.entries) {
		if x.key.day == day && x.key.zone == key.zone && !x.dead {
			if x.key == key && time.Since(x.born) < c.MaxAge {
				e = x
			} else {
				c.drop(x)
			}
		}
	}
	if e == nil {
		var r [8]byte
		rand.Read(r[:])
		// refs starts at 1, the asker's: the eviction that follows must not take the entry it was made for
		e = &asofEntry{key: key, ready: make(chan struct{}), born: time.Now(), used: time.Now(), refs: 1,
			file: filepath.Join(c.dir, "asof-"+hex.EncodeToString(r[:])+".db")}
		c.entries = append(c.entries, e)
		c.evictOver()
		go c.fill(e, src, day, zone, now)
	} else {
		e.refs++
	}
	if e.timer != nil {
		e.timer.Stop()
	}
	c.mu.Unlock()
	select {
	case <-e.ready:
	case <-ctx.Done():
		c.release(e)
		return nil, nil, ctx.Err()
	}
	if e.err != nil {
		c.release(e)
		return nil, nil, e.err
	}
	var once sync.Once
	return e.snap, func() { once.Do(func() { c.release(e) }) }, nil
}

// fill builds the entry's snapshot. It does not stop when the request that began it does: the others wait on it too.
func (c *AsOfCache) fill(e *asofEntry, src *Store, day string, zone *time.Location, now time.Time) {
	c.builds <- struct{}{}
	c.mu.Lock()
	if e.dead && e.refs == 0 {
		// evicted or replaced while it waited its turn, and nobody wants it
		e.err = errors.New("snapshot dropped before it was built")
		close(e.ready)
		c.mu.Unlock()
		<-c.builds
		return
	}
	c.mu.Unlock()
	var snap *Snapshot
	err := os.MkdirAll(c.dir, 0o700)
	if err == nil {
		c.sweepStale()
		snap, err = src.buildAsOf(context.WithoutCancel(context.Background()), e.file, c.build, day, zone, now)
	}
	<-c.builds
	c.mu.Lock()
	e.snap, e.err = snap, err
	if err != nil {
		c.drop(e)
	}
	close(e.ready)
	c.mu.Unlock()
}

// evictOver drops the least recently used entries beyond Keep; mu is held.
func (c *AsOfCache) evictOver() {
	for {
		live, oldest := 0, (*asofEntry)(nil)
		for _, x := range c.entries {
			// one that someone holds or waits for stays, so a burst of days is not evicted from under its askers
			live++
			if x.dead || x.refs > 0 {
				continue
			}
			if oldest == nil || x.used.Before(oldest.used) {
				oldest = x
			}
		}
		if live <= c.Keep || oldest == nil {
			return
		}
		c.drop(oldest)
	}
}

// drop takes the entry out of the cache; its file goes when nobody holds it. mu is held.
func (c *AsOfCache) drop(e *asofEntry) {
	if e.dead {
		return
	}
	e.dead = true
	for i, x := range c.entries {
		if x == e {
			c.entries = append(c.entries[:i], c.entries[i+1:]...)
			break
		}
	}
	if e.timer != nil {
		e.timer.Stop()
	}
	if e.refs == 0 {
		go c.close(e)
	}
}

func (c *AsOfCache) release(e *asofEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e.refs--
	e.used = time.Now()
	if e.refs > 0 || e.dead {
		if e.dead && e.refs == 0 {
			go c.close(e)
		}
		return
	}
	c.evictOver()
	e.timer = time.AfterFunc(c.Idle, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if e.refs == 0 {
			c.drop(e)
		}
	})
}

// close waits for the build to end, then closes the database and deletes its file.
func (c *AsOfCache) close(e *asofEntry) {
	<-e.ready
	if e.snap != nil {
		e.snap.Store.Close()
		e.snap.DB.Close()
	}
	removeDB(e.file)
}

// Close drops everything: the files go as soon as nobody holds them.
func (c *AsOfCache) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range append([]*asofEntry(nil), c.entries...) {
		c.drop(e)
	}
}
