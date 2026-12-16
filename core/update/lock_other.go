//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package update

import "errors"

// lockFile: no lock that the system drops at the process's death exists here, and a lock file that a killed process
// leaves behind would block every later update, so on these systems an update is refused rather than run unlocked.
func lockFile(path string) (func(), error) {
	return nil, errors.New("updating in place is not supported on this operating system")
}
