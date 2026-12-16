package ui

import (
	"fmt"
	"os/exec"
	"runtime"
)

// OpenBrowser shows a file or an address in the owner's system browser. It starts the platform's opener directly,
// never through a shell, and does not wait for it.
func OpenBrowser(target string) error {
	name, args := openCommand(runtime.GOOS, target)
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open the system browser: %w", err)
	}
	go cmd.Wait() // reap it: the opener may stay around as long as the browser does
	return nil
}
