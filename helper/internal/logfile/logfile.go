// Package logfile is the helper's own log, helper.log in its config
// folder: always written, however the helper was started (at login, by the
// installer, by hand), and capped in size. When a write would take it past
// the cap, helper.log becomes helper.log.1 (replacing the older one) and a
// new helper.log starts, so the two together stay under twice the cap.
package logfile

import (
	"io"
	"os"
	"path/filepath"
	"sync"
)

// MaxSize is the cap the helper uses.
const MaxSize = 1 << 20

// Log is a size-capped log file. It is safe for concurrent use.
type Log struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

// Open opens (or creates) the log at path, moving it aside first if it is
// already at the cap.
func Open(path string, max int64) (*Log, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	l := &Log{path: path, max: max}
	if st, err := os.Stat(path); err == nil && st.Size() >= max {
		if err := os.Rename(path, path+".1"); err != nil {
			return nil, err
		}
	}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *Log) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f, l.size = f, st.Size()
	return nil
}

// Write appends p, rotating first if p would take the log past the cap.
func (l *Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return 0, os.ErrClosed
	}
	if l.size > 0 && l.size+int64(len(p)) > l.max {
		l.f.Close()
		l.f = nil
		if err := os.Rename(l.path, l.path+".1"); err != nil {
			return 0, err
		}
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

// Close closes the log.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}

// Tee writes to log, then to also, ignoring a failure of also (a Windows
// GUI program has no standard error to write to).
func Tee(log io.Writer, also io.Writer) io.Writer { return tee{log, also} }

type tee struct{ log, also io.Writer }

func (t tee) Write(p []byte) (int, error) {
	n, err := t.log.Write(p)
	t.also.Write(p)
	return n, err
}
