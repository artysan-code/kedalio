package ui

import "syscall"

// HardenProcess asks the system not to let another process of the same user read this one's memory (the token of a
// sign-in lives there and nowhere else, ADR 0010) and not to write a core file. Best effort: a refusal changes nothing.
func HardenProcess() {
	const prSetDumpable = 4
	syscall.RawSyscall(syscall.SYS_PRCTL, prSetDumpable, 0, 0)
	syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{})
}
