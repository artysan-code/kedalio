//go:build windows

package update

import (
	"errors"
	"syscall"
)

// errSharingViolation is what Windows answers to an open that asks for a file another handle holds without sharing.
const errSharingViolation syscall.Errno = 32

// lockFile takes the lock by opening path (created if missing) with no sharing at all: while this handle is open, any
// other open of the file fails with a sharing violation, which is "busy". Windows closes the handle when the process
// ends, however it ends, so a killed update never leaves a lock that blocks the next one. The file stays, empty.
func lockFile(path string) (release func(), err error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		if errors.Is(err, errSharingViolation) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return func() { syscall.CloseHandle(h) }, nil
}
