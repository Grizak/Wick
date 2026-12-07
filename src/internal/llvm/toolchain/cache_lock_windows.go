//go:build windows

package toolchain

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

type cacheFileLock struct {
	file       *os.File
	overlapped windows.Overlapped
}

func acquireCacheFileLock(path string, exclusive, nonblocking bool) (*cacheFileLock, bool, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, false, err
	}

	lock := &cacheFileLock{file: file}
	var flags uint32
	if exclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	if nonblocking {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	if err := windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, 1, 0, &lock.overlapped); err != nil {
		if closeErr := file.Close(); closeErr != nil {
			return nil, false, fmt.Errorf("%w; failed to close lock file: %v", err, closeErr)
		}
		if nonblocking && errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return lock, true, nil
}

func (lock *cacheFileLock) Close() error {
	unlockErr := windows.UnlockFileEx(windows.Handle(lock.file.Fd()), 0, 1, 0, &lock.overlapped)
	closeErr := lock.file.Close()
	if unlockErr != nil {
		if closeErr != nil {
			return fmt.Errorf("%w; failed to close lock file: %v", unlockErr, closeErr)
		}
		return unlockErr
	}
	return closeErr
}
