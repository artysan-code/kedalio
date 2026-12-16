package main

import (
	"strings"
	"testing"

	"kedalio/core/recalleval"
)

// a file with only questions of kind none has no totals, and its summary still says how they went.
func TestSummaryPrintsAModeWithOnlyNoneQuestions(t *testing.T) {
	var b strings.Builder
	Result{None: map[string]recalleval.NoneTotals{"recall": {Count: 2, Passed: 1, Answered: 1}}}.summary(&b)
	if want := "none recall: 2 questions, 0 errors, 1 passed (no page returned), 1 answered"; !strings.Contains(b.String(), want) {
		t.Errorf("the summary lacks %q:\n%s", want, b.String())
	}
}
