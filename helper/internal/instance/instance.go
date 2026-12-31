// Package instance keeps the HOPS helper to one copy per state folder (an
// installed one has a single state folder), with a lock file there. The
// OS drops the lock when the process ends, however it ends, so a crash never
// leaves a stale lock.
package instance

import (
	"errors"
	"os"
	"path/filepath"
)

// ErrRunning means another copy of the helper holds the lock.
var ErrRunning = errors.New("The HOPS helper is already running")

// Lock is a held single-instance lock.
type Lock struct {
	f *os.File
}

// Acquire takes the lock at path, creating its folder if needed. It returns
// ErrRunning if another process (or another Acquire) holds it.
func Acquire(path string) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, err
	}
	return &Lock{f: f}, nil
}

// Release gives the lock up.
func (l *Lock) Release() error {
	unlockFile(l.f)
	return l.f.Close()
}
