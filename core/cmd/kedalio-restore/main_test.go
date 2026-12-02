package main

import (
	"bytes"
	"strings"
	"testing"

	"kedalio/core/vault"
)

func TestRecoveryKeyTellsMissingFromMalformed(t *testing.T) {
	if _, err := recoveryKey("  "); err == nil || !strings.Contains(err.Error(), "is needed") {
		t.Fatalf("a missing code: %v", err)
	}
	if _, err := recoveryKey("not-a-code"); err == nil || !strings.Contains(err.Error(), "not a valid recovery code") {
		t.Fatalf("a malformed code: %v", err)
	}
	raw := bytes.Repeat([]byte{7}, 32)
	got, err := recoveryKey(vault.RecoveryCode(raw))
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("a valid code: %v", err)
	}
}

func TestFromCannotBeCombinedWithTheStoreFlags(t *testing.T) {
	for _, extra := range [][]string{{"-endpoint", "https://example.com"}, {"-bucket", "b"}} {
		args := append([]string{"-from", t.TempDir(), "-to", t.TempDir()}, extra...)
		if err := run(args); err == nil || !strings.Contains(err.Error(), "cannot be combined") {
			t.Fatalf("%v: %v", extra, err)
		}
	}
}

func TestFromNeedsNoStoreKeysButStillTheRecoveryCode(t *testing.T) {
	t.Setenv("KEDALIO_RECOVERY_CODE", "")
	err := run([]string{"-from", t.TempDir(), "-to", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "KEDALIO_RECOVERY_CODE") {
		t.Fatalf("%v", err)
	}
}

func TestAnEmptyFromIsAnErrorNotAFallbackToTheStore(t *testing.T) {
	err := run([]string{"-from", "", "-to", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "-from is empty") {
		t.Fatalf("%v", err)
	}
}
