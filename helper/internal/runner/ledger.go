package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/utcstamp"
)

// Record is what the helper writes down about a run before it lets it
// go on (macOS), so the next helper can stop it if this one is killed
// outright: its process group (the script's own pid), the script's exact
// start time, its session (the helper's), its user and the computer's
// boot time. Together they tell the script's processes apart from any that
// later reuse the same pid.
type Record struct {
	RunID       string   `json:"runId"`
	Action      string   `json:"action"`
	Pgid        int      `json:"pgid"`
	LeaderStart ProcTime `json:"leaderStart"`
	Sid         int      `json:"sid"`
	UID         uint32   `json:"uid"`
	Boot        ProcTime `json:"boot"`
}

// Ledger is runs.json in the helper's state folder: a Record for each run
// still going. Every change is written at once, through a temporary file
// that is synced and renamed over it, so a helper killed mid-write leaves
// the old file or the new one, never half of one.
type Ledger struct {
	path string
	mu   sync.Mutex
	recs map[string]Record
}

// LedgerFile is the ledger's name in the state folder.
const LedgerFile = "runs.json"

// OpenLedger reads the ledger at path (none yet: empty). A file that isn't
// a ledger is moved aside (runs.json.unreadable-<time>) and the error says
// so: the runs it named can't be checked. A file that can't be read is an
// error, and the ledger is nil.
func OpenLedger(path string) (*Ledger, error) {
	l := &Ledger{path: path, recs: map[string]Record{}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the record of running scripts %s: %w", path, err)
	}
	recs, err := parseRecords(raw)
	if err != nil {
		aside := fmt.Sprintf("%s.unreadable-%s", path, utcstamp.Compact(time.Now()))
		if rerr := os.Rename(path, aside); rerr != nil {
			return nil, fmt.Errorf("the record of running scripts %s is damaged (%v) and couldn't be moved aside: %w", path, err, rerr)
		}
		return l, fmt.Errorf("the record of running scripts %s was damaged (%v); it is kept as %s, and scripts it named can't be checked", path, err, filepath.Base(aside))
	}
	for _, r := range recs {
		l.recs[r.RunID] = r
	}
	return l, nil
}

// ReadLedger is a ledger read from raw, kept in memory only (nothing is
// written back): for the uninstall, run as root, which must not write in
// the account's folder.
func ReadLedger(raw []byte) (*Ledger, error) {
	recs, err := parseRecords(raw)
	if err != nil {
		return nil, err
	}
	l := &Ledger{recs: map[string]Record{}}
	for _, r := range recs {
		l.recs[r.RunID] = r
	}
	return l, nil
}

func parseRecords(raw []byte) ([]Record, error) {
	var f struct {
		Runs []Record `json:"runs"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	for _, r := range f.Runs {
		if r.RunID == "" || r.Pgid <= 1 {
			return nil, fmt.Errorf("a run without an id or process group")
		}
	}
	return f.Runs, nil
}

// Records lists the runs, oldest start first.
func (l *Ledger) Records() []Record {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Record, 0, len(l.recs))
	for _, r := range l.recs {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LeaderStart != out[j].LeaderStart {
			return out[i].LeaderStart.Before(out[j].LeaderStart)
		}
		return out[i].RunID < out[j].RunID
	})
	return out
}

// Put adds r and writes the ledger. If the write fails, r is not kept.
func (l *Ledger) Put(r Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recs[r.RunID] = r
	if err := l.saveLocked(); err != nil {
		delete(l.recs, r.RunID)
		return err
	}
	return nil
}

// Remove drops the run's record and writes the ledger.
func (l *Ledger) Remove(runID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.recs[runID]; !ok {
		return nil
	}
	delete(l.recs, runID)
	return l.saveLocked()
}

// writeLedger is the atomic write; a test may make it fail.
var writeLedger = func(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".runs-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	serr := tmp.Sync()
	cerr := tmp.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	// The rename itself is made durable by syncing the folder.
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

func (l *Ledger) saveLocked() error {
	if l.path == "" {
		return nil // ReadLedger's: memory only
	}
	runs := make([]Record, 0, len(l.recs))
	for _, r := range l.recs {
		runs = append(runs, r)
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].RunID < runs[j].RunID })
	b, err := json.Marshal(struct {
		Runs []Record `json:"runs"`
	}{runs})
	if err != nil {
		return err
	}
	if err := writeLedger(l.path, b); err != nil {
		return fmt.Errorf("writing the record of running scripts %s: %w", l.path, err)
	}
	return nil
}
