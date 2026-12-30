// Package logfile is the helper's own log, helper.log in its state
// folder: always written, however the helper was started (as this computer
// starts, by the installer, by hand), and capped in size. When a write would take it past
// the cap, helper.log becomes helper.log.1 (replacing the older one) and a
// new helper.log starts, so the two together stay under twice the cap.
package logfile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/utcstamp"
)

// MaxSize is the cap the helper uses.
const MaxSize = 1 << 20

// Stamp is the time at the start of each log line: UTC, marked with a Z
// ("2026-11-25T04:20:57Z"), so a line reads the same whichever computer's
// clock or zone it is read against (HOPS's one-time-zone rule, tenet 13).
func Stamp(t time.Time) string { return utcstamp.Line(t) }

// Stamped writes each write (one log line, as the log package makes them)
// to w with Stamp in front. Loggers writing through it use no flags of their
// own (log.New(Stamped(w), "", 0)), so no line carries the computer's own zone.
func Stamped(w io.Writer) io.Writer { return stamped{w} }

type stamped struct{ w io.Writer }

func (s stamped) Write(p []byte) (int, error) {
	line := make([]byte, 0, 21+len(p))
	line = append(line, Stamp(time.Now())...)
	line = append(line, ' ')
	line = append(line, p...)
	if _, err := s.w.Write(line); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Log is a size-capped log file. It is safe for concurrent use.
type Log struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
	// limit is when to rotate next: max, or after a failed rotation the
	// next cap crossing from there.
	limit int64
}

// Open opens (or creates) the log at path, moving it aside first if it is
// already at the cap.
func Open(path string, max int64) (*Log, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	l := &Log{path: path, max: max, limit: max}
	var rerr error
	if st, err := os.Stat(path); err == nil && st.Size() >= max {
		rerr = os.Rename(path, path+".1")
	}
	if err := l.open(); err != nil {
		return nil, err
	}
	if rerr != nil {
		l.rotationFailed(rerr)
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
	if l.size > 0 && l.size+int64(len(p)) > l.limit {
		l.f.Close()
		rerr := os.Rename(l.path, l.path+".1")
		if err := l.open(); err != nil {
			l.f = nil
			return 0, err
		}
		if rerr != nil {
			l.rotationFailed(rerr)
		} else {
			l.limit = l.max
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

// rotationFailed: the log carries on in the same file, past the cap, says
// so once, and tries again at the next cap crossing. (On Windows a rename
// fails while any other program has the file open.)
func (l *Log) rotationFailed(err error) {
	note := fmt.Sprintf("%s logfile: couldn't start a new helper.log (%v); carrying on in this one\n",
		Stamp(time.Now()), err)
	n, _ := l.f.WriteString(note)
	l.size += int64(n)
	l.limit = l.size + l.max
}

// AppendLine adds one timestamped line to the log at path, never rotating
// it: for a copy of the helper that doesn't hold the lock (one refused as
// "already running"), which must not move the running helper's log aside.
func AppendLine(path, msg string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, werr := fmt.Fprintf(f, "%s %s\n", Stamp(time.Now()), msg)
	return errors.Join(werr, f.Close())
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
