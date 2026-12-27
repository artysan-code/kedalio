package main

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Timing is the -timing report. It is the machine's, so it is in the JSON only when asked for.
type Timing struct {
	// Questions is the count of the questions asked, with, and the median, 95th percentile and slowest, in ms.
	Questions int     `json:"questions"`
	MedianMS  float64 `json:"warm_median_ms"`
	P95MS     float64 `json:"warm_p95_ms"`
	MaxMS     float64 `json:"warm_max_ms"`
	// PeakBeforeKB and PeakKB are the process's high-water mark of resident memory (VmHWM) before the questions and at the end.
	PeakBeforeKB int64 `json:"peak_before_kb"`
	PeakKB       int64 `json:"peak_kb"`
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func (t *Timing) finish(times []time.Duration) {
	t.Questions = len(times)
	if len(times) > 0 {
		s := slices.Clone(times)
		slices.Sort(s)
		t.MedianMS, t.P95MS, t.MaxMS = ms(s[len(s)/2]), ms(s[min(len(s)-1, len(s)*95/100)]), ms(s[len(s)-1])
	}
	t.PeakKB = peakKB()
}

func (t *Timing) print(w io.Writer) {
	fmt.Fprintf(w, "timing: %d questions warm, median %.1f ms, p95 %.1f ms, max %.1f ms\n", t.Questions, t.MedianMS, t.P95MS, t.MaxMS)
	fmt.Fprintf(w, "timing: peak resident memory (VmHWM) %.0f MB, %.0f MB before the questions\n", float64(t.PeakKB)/1024, float64(t.PeakBeforeKB)/1024)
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
