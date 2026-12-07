//go:build linux || darwin

package toolchain

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

type cacheFileLock struct {
	file *os.File
}

func acquireCacheFileLock(path string, exclusive, nonblocking bool) (*cacheFileLock, bool, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, false, err
	}

	how := unix.LOCK_SH
	if exclusive {
		how = unix.LOCK_EX
	}
	if nonblocking {
		how |= unix.LOCK_NB
	}
	if err := unix.Flock(int(file.Fd()), how); err != nil {
		if closeErr := file.Close(); closeErr != nil {
			return nil, false, fmt.Errorf("%w; failed to close lock file: %v", err, closeErr)
		}
		if nonblocking && (errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK)) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &cacheFileLock{file: file}, true, nil
}

func (lock *cacheFileLock) Close() error {
	unlockErr := unix.Flock(int(lock.file.Fd()), unix.LOCK_UN)
	closeErr := lock.file.Close()
	if unlockErr != nil {
		if closeErr != nil {
			return fmt.Errorf("%w; failed to close lock file: %v", unlockErr, closeErr)
		}
		return unlockErr
	}
	return closeErr
}
