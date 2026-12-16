package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"kedalio/core/memory"
)

// asofRun is what -as-of needs to build the snapshot by hand, to time its first (cold) build.
type asofRun struct {
	cache *memory.AsOfCache
	store *memory.Store
	zone  *time.Location
}

// Timing is the -timing report. It is the machine's, so it is in the JSON only when asked for.
type Timing struct {
	// ColdBuildMS is the first build of the -as-of snapshot, PagesInSnapshot what it holds.
	ColdBuildMS     float64 `json:"cold_build_ms,omitempty"`
	PagesInSnapshot int     `json:"pages_in_snapshot,omitempty"`
	SnapshotFileKB  int64   `json:"snapshot_file_kb,omitempty"` // the file and its log
	// Questions are asked warm (the snapshot is kept): the count, and the median, 95th percentile and slowest, in ms.
	Questions int     `json:"questions"`
	MedianMS  float64 `json:"warm_median_ms"`
	P95MS     float64 `json:"warm_p95_ms"`
	MaxMS     float64 `json:"warm_max_ms"`
	// PeakBeforeKB and PeakKB are the process's high-water mark of resident memory (VmHWM) before the build and at the end.
	PeakBeforeKB int64 `json:"peak_before_kb"`
	PeakKB       int64 `json:"peak_kb"`
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// coldBuild builds the snapshot once and lets go of it (the cache keeps it for the questions).
func coldBuild(ctx context.Context, c config, now time.Time, tm *Timing) error {
	began := time.Now()
	snap, release, err := c.asof.cache.Get(ctx, c.asof.store, c.asOf, c.asof.zone, now)
	if err != nil {
		return fmt.Errorf("-as-of %s: %w", c.asOf, err)
	}
	tm.ColdBuildMS = ms(time.Since(began))
	tm.PagesInSnapshot = snap.Pages
	if files := c.asof.cache.Files(); len(files) == 1 {
		// the log beside the file holds most of a fresh build until it is checkpointed
		for _, suffix := range []string{"", "-wal"} {
			if st, err := os.Stat(files[0] + suffix); err == nil {
				tm.SnapshotFileKB += st.Size() / 1024
			}
		}
	}
	release()
	return nil
}

func (t *Timing) finish(times []time.Duration) {
	t.Questions = len(times)
	if len(times) > 0 {
		s := slices.Clone(times)
		slices.Sort(s)
		t.MedianMS, t.P95MS, t.MaxMS = ms(s[len(s)/2]), ms(s[min(len(s)-1, len(s)*95/100)]), ms(s[len(s)-1])
	}
	t.PeakKB = peakKB()
}

func (t *Timing) print(w io.Writer, asOf string) {
	if asOf != "" {
		fmt.Fprintf(w, "timing: cold build of %s %.0f ms (%d pages, file %d KB)\n", asOf, t.ColdBuildMS, t.PagesInSnapshot, t.SnapshotFileKB)
	}
	fmt.Fprintf(w, "timing: %d questions warm, median %.1f ms, p95 %.1f ms, max %.1f ms\n", t.Questions, t.MedianMS, t.P95MS, t.MaxMS)
	fmt.Fprintf(w, "timing: peak resident memory (VmHWM) %.0f MB, %.0f MB before the build\n", float64(t.PeakKB)/1024, float64(t.PeakBeforeKB)/1024)
}

// peakKB is the process's VmHWM in kB from /proc, 0 where there is none.
func peakKB() int64 {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "VmHWM:"); ok {
			n, _ := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "kB")), 10, 64)
			return n
		}
	}
	return 0
}
