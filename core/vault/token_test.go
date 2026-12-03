package vault

import "testing"

// The fake keys are built at run time: a literal one in the source would be flagged by secret scanners.
func TestTokenLike(t *testing.T) {
	for in, want := range map[string]bool{
		"notes/" + "gh" + "p_abcdefghijklmnop1234567890abcdefghij.md":                                     true,
		"notes/" + "AK" + "IAIOSFODNN7EXAMPLE.md":                                                         true,
		"notes/" + "aki" + "aiosfodnn7example.md":                                                         true,
		"notes/" + "sk" + "-proj-Ab3dEf6hIj9kLm2nOp5qRs8tUv1wXy4zAb3dEf6h.md":                             true,
		"notes/" + "sk" + "-ant-api03-Ab3dEf6hIj9kLm2nOp5qRs8tUv1wXy4z.md":                                true,
		"notes/" + "github" + "_pat_11ABCDEFG0AbCdEfGhIjKl_mNoPqRsTuVwXyZ0123456789AbCdEfGhIjKlMnOpQr.md": true,
		"notes/" + "xo" + "xb-123456789012-987654321098-AbCdEf1234567890.md":                              true,
		"notes/" + "gl" + "pat-Ab3dEf6hIj9kLm2nOp5q.md":                                                   true,
		"notes/sk-learn-notes.md":                                                                         false,
		"notes/sk-learn-with-pipelines-and-grid-search.md":                                                false,
		"notes/ghp_notes.md":     false,
		"notes/akia-festival.md": false,
		"notes/tea.md":           false,
	} {
		if got := TokenLike(in); got != want {
			t.Errorf("TokenLike(%q) = %v, want %v", in, got, want)
		}
	}
}
