//go:build !windows

package aihub

import (
	"os"
	"syscall"
)

// lockFile takes an exclusive lock on f that other processes honour, and returns how to release it.
func lockFile(f *os.File) (unlock func(), err error) {
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return nil, err
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }, nil
}
