package selfinstall

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The log of a run. Each line is "<time> <mark> <text>", its time in UTC. Its first line says which run it is of. Windows show it as
// it grows; to an admin who opens it later it says what was done, and when.
const (
	markSaid   = ' ' // what is being done
	markNote   = '~' // only for the log: the plan, and what the system's tools said
	markResult = '|' // how it ended, in the words for the admin
	markAsk    = '?' // a question
	markOwn    = '=' // for the windows, one of these:

	ownRun      = "run " // and the run's id
	ownAsks     = "asks" // the question above waits for an answer
	ownAnswered = "answered"
	ownEnded    = "ended " // and one of the 3 below
	ownShown    = "shown"  // the result was shown on a terminal

	endInstalled = "installed"
	endAgain     = "again"
	endFailed    = "failed"
)

// logGrew lets a test wait for a line.
var logGrew = func() {}

// runLog is the log as its worker writes it.
type runLog struct {
	mu      sync.Mutex
	write   func([]byte) (int, error)
	sync    func() error
	now     func() time.Time
	waiting []byte // what couldn't be written yet: the disk may have room again
	problem error  // why not
}

// startLog begins the log of a run, and keeps the one before. The folder it is in may belong to others too, so it is always a new
// file, and never one that a link leads to.
func startLog(l Layout, id string, now func() time.Time) (*runLog, error) {
	file := l.LogFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil { // #nosec G301 -- /var/log, which every computer has
		return nil, couldnt("make the folder", filepath.Dir(file), err)
	}
	if there, err := exists(file); err != nil {
		return nil, err
	} else if there {
		if err := rename(file, file+".1"); err != nil {
			return nil, err
		}
	}
	f, err := do.Create(file)
	if err != nil {
		return nil, couldnt("make the file", file, err)
	}
	r := &runLog{write: f.Write, sync: func() error { return do.Sync(f) }, now: now}
	r.line(markOwn, ownRun+id)
	if r.problem != nil {
		return nil, couldnt("write", file, r.problem)
	}
	return r, nil
}

func (r *runLog) line(mark rune, text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	at := hopstime.Stamp(r.now())
	for line := range strings.SplitSeq(strings.TrimSuffix(text, "\n"), "\n") {
		r.waiting = append(r.waiting, strings.TrimRight(at+" "+string(mark)+" "+hopsfind.Shown(line), " ")+"\n"...)
	}
	n, err := r.write(r.waiting)
	r.waiting, r.problem = r.waiting[n:], err
	logGrew()
}

func (r *runLog) say(text string) { r.line(markSaid, text) }

// end writes how the run ended, onto the disk. An error is that somebody who looks won't see it all.
func (r *runLog) end(text, how string) error {
	r.line(markResult, text)
	r.line(markOwn, ownEnded+how)
	r.mu.Lock()
	defer r.mu.Unlock()
	return errors.Join(r.problem, r.sync())
}

// logLine is a line of a log.
type logLine struct {
	at   time.Time
	mark rune
	text string
}

// logReader reads the log of 1 run while it grows.
type logReader struct {
	file string
	id   string // "" is any run's
	f    *os.File
	half []byte // the beginning of a line
}

// next is the lines that came since. None is no error: the run may not have begun its log.
func (r *logReader) next() ([]logLine, error) {
	opened := false
	if r.f == nil {
		f, err := openLog(r.file)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		r.f, opened = f, true
	}
	b, err := io.ReadAll(r.f)
	if err != nil {
		if opened {
			r.close()
		}
		return nil, couldnt("read", r.file, err)
	}
	b = append(r.half, b...)
	end := bytes.LastIndexByte(b, '\n') + 1
	r.half = bytes.Clone(b[end:])
	var lines []logLine
	for text := range strings.Lines(string(b[:end])) {
		if l, ok := parseLine(strings.TrimSuffix(text, "\n")); ok {
			lines = append(lines, l)
		}
	}
	if opened && r.id != "" && (len(lines) == 0 || lines[0].mark != markOwn || lines[0].text != ownRun+r.id) {
		r.close() // it is still that of the run before
		return nil, nil
	}
	return lines, nil
}

func (r *logReader) close() {
	if r.f != nil {
		_ = r.f.Close() // it was only read, or shown has said what went wrong
	}
	r.f, r.half = nil, nil
}

// shown notes that the result was shown, in the very file that it was read from.
func (r *logReader) shown(now time.Time) error {
	if _, err := r.f.WriteString(hopstime.Stamp(now) + " " + string(markOwn) + " " + ownShown + "\n"); err != nil {
		return couldnt("write", r.file, err)
	}
	return nil
}

func parseLine(text string) (l logLine, ok bool) {
	stamp, rest, _ := strings.Cut(text, " ")
	at, ok := hopstime.Parse(stamp)
	if !ok || rest == "" {
		return l, false
	}
	l = logLine{at: at, mark: rune(rest[0])}
	if len(rest) > 2 {
		l.text = rest[2:]
	}
	return l, true
}

// openLog opens the log as it is, never by a link, and only when it is root's own: others may be able to put something in its
// folder.
func openLog(file string) (*os.File, error) {
	f, err := os.OpenFile(file, os.O_RDWR|os.O_APPEND|dontFollow|dontWait, 0) // #nosec G304 -- a fixed name
	if err != nil {
		return nil, couldnt("read", file, err)
	}
	info, err := f.Stat()
	switch {
	case err != nil:
		err = couldnt("look at", file, err)
	case !info.Mode().IsRegular() || !isRoots(info):
		err = &problem{named(file) + " isn't the file that this command wrote", fs.ErrInvalid}
	default:
		return f, nil
	}
	_ = f.Close() // it wasn't used
	return nil, err
}

// lastRun is a run that has ended.
type lastRun struct {
	at     time.Time // when it ended
	result string    // "" when it was cut off
	shown  bool
}

// lastRun is what the log says of the last run, nil when there is no log.
func (r *logReader) lastRun() (*lastRun, error) {
	lines, err := r.next()
	if err != nil || r.f == nil {
		return nil, err
	}
	last := &lastRun{}
	var result []string
	ended := false
	for _, l := range lines {
		switch {
		case l.mark == markResult:
			result = append(result, l.text)
		case l.mark == markOwn && strings.HasPrefix(l.text, ownEnded):
			ended, last.at = true, l.at
		case l.mark == markOwn && l.text == ownShown:
			last.shown = true
		}
	}
	if ended {
		last.result = strings.Join(result, "\n") + "\n"
	}
	return last, nil
}
