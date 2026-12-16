//go:build !linux

package ui

// HardenProcess is only done where the system offers it (Linux); elsewhere the token's protection is the user's own
// account, as for any program of theirs.
func HardenProcess() {}
