package discovery

import (
	"context"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// recordSink is a test's Sink: it keeps every fact in memory, in order, as the tables would (one scan: Start
// removes the previous one's facts first), and refuses as they would: a write for a replaced scan
// (ErrScanReplaced), a finding after the end (ErrScanFinished). failStart / failWrites make it fail.
type recordSink struct {
	mu sync.Mutex
	sinkData
	failStart    error
	failWrites   error
	failWarnings error // only AddWarning fails
	failResults  error // only AddResult fails
	failEntries  error // only AddFileEntries fails
	failFinish   error // only Finish fails
	failProgress error // only Progress fails
	failClear    error // only Clear fails
	// defs is the detector definitions Detectors answers (kept across scans, as settings are);
	// failDetectors makes it fail.
	defs          []scanfacts.Detector
	failDetectors error
	// tiles: the links tiles have (kept across scans, as tiles are): a row with one of them is Added, so
	// SetResultDomain with a link leaves its link and its check, as the tables do. failMark makes
	// SetResultDomain fail when it changes only the check (no link).
	tiles    map[string]bool
	failMark error
	// typed: the names typed in a row's Edit… (by result id), as the tables keep them: an Added row's answer names
	// its tile by it, else by HOPS's name, else by its address.
	typed map[int64]string
	// lastID is the last result id given: ids never repeat across scans, as the tables' (AUTOINCREMENT).
	lastID int64
}

// sinkData is what the sink holds: the latest scan's facts.
type sinkData struct {
	calls    []string // each write's name, in order (across scans)
	token    int64
	base     int64 // the last result id given before this scan (its first result is base+1)
	scan     *scanfacts.NewScan
	state    string // "", running, complete, cancelled, failed
	end      scanfacts.ScanEnd
	progress [2]int
	results  []scanfacts.NewResult
	leftOut  []scanfacts.LeftOut
	gateway  *scanfacts.Gateway
	slow     map[string]scanfacts.SlowHost
	entries  []scanfacts.FileEntry
	warnings []scanfacts.Warning
	lost     bool
}

var _ scanfacts.Sink = (*recordSink)(nil)

func newRecordSink() *recordSink {
	return &recordSink{sinkData: sinkData{slow: map[string]scanfacts.SlowHost{}}}
}

// in checks run is the current scan and, when finding, that it still runs; it records the call.
func (s *recordSink) in(name string, run scanfacts.Run, finding bool) error {
	s.calls = append(s.calls, name)
	if s.failWrites != nil {
		return s.failWrites
	}
	if s.scan == nil || run.Token != s.token {
		return scanfacts.ErrScanReplaced
	}
	if finding && s.state != "running" {
		return scanfacts.ErrScanFinished
	}
	return nil
}

func (s *recordSink) Start(_ context.Context, n scanfacts.NewScan) (scanfacts.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "start")
	if s.failStart != nil {
		return scanfacts.Run{}, s.failStart
	}
	s.sinkData = sinkData{calls: s.calls, token: s.token + 1, base: s.lastID, scan: &n, state: "running",
		slow: map[string]scanfacts.SlowHost{}}
	return scanfacts.Run{Token: s.token, StartedAt: n.At}, nil
}

func (s *recordSink) Progress(_ context.Context, run scanfacts.Run, done, total int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.in("progress", run, true); err != nil {
		return err
	}
	if s.failProgress != nil {
		return s.failProgress
	}
	s.progress = [2]int{done, total}
	return nil
}

func (s *recordSink) Finish(_ context.Context, run scanfacts.Run, e scanfacts.ScanEnd) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.in("finish", run, false); err != nil {
		return false, err
	}
	if s.failFinish != nil {
		return false, s.failFinish
	}
	if s.state != "running" {
		return false, nil
	}
	s.state, s.end = e.State, e
	return true, nil
}

// Clear empties the latest scan, as the tables' Clear: a later write of its run is refused (no scan). failClear
// makes it fail, leaving everything as it was.
func (s *recordSink) Clear(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "clear")
	if s.failClear != nil {
		return s.failClear
	}
	s.sinkData = sinkData{calls: s.calls, token: s.token, base: s.lastID, slow: map[string]scanfacts.SlowHost{}}
	return nil
}

func (s *recordSink) Unfinished(context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "unfinished")
	return s.state == "running", nil
}

func (s *recordSink) FailUnfinished(_ context.Context, kind string, at int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "fail-unfinished")
	if s.failWrites != nil {
		return false, s.failWrites
	}
	if s.state != "running" {
		return false, nil
	}
	s.state, s.end = "failed", scanfacts.ScanEnd{State: "failed", Failure: kind, At: at}
	return true, nil
}

func (s *recordSink) AddResult(_ context.Context, run scanfacts.Run, r scanfacts.NewResult) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.in("result", run, true); err != nil {
		return 0, err
	}
	if s.failResults != nil {
		return 0, s.failResults
	}
	s.results = append(s.results, r)
	s.lastID++
	return s.lastID, nil
}

func (s *recordSink) SetResultDomain(_ context.Context, run scanfacts.Run, id int64, link string, dc scanfacts.DomainCheck) (bool, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.in("result-domain", run, true); err != nil {
		return false, "", err
	}
	i := id - s.base - 1 // this scan's results are numbered on from the ids before it
	if i < 0 || int(i) >= len(s.results) {
		return false, "", scanfacts.ErrScanReplaced
	}
	if link == "" && s.failMark != nil {
		return false, "", s.failMark
	}
	r := &s.results[i]
	if link != "" && s.tiles[r.URL] {
		// Added: its link and its check are left as they are; the answer names its tile.
		tile := s.typed[id]
		if tile == "" {
			tile = r.Name
		}
		if tile == "" {
			tile = r.Host
		}
		return false, tile, nil
	}
	r.Domain = &dc
	if link == "" {
		return false, "", nil
	}
	r.URL = link
	return true, "", nil
}

func (s *recordSink) AddLeftOut(_ context.Context, run scanfacts.Run, l scanfacts.LeftOut) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.in("left-out", run, true); err != nil {
		return err
	}
	s.leftOut = append(s.leftOut, l)
	return nil
}

func (s *recordSink) SetGateway(_ context.Context, run scanfacts.Run, g scanfacts.Gateway) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.in("gateway", run, true); err != nil {
		return err
	}
	s.gateway = &g
	return nil
}

func (s *recordSink) SetSlowHost(_ context.Context, run scanfacts.Run, h scanfacts.SlowHost) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.in("slow-host", run, true); err != nil {
		return err
	}
	s.slow[h.Host] = h
	return nil
}

func (s *recordSink) AddFileEntries(_ context.Context, run scanfacts.Run, entries []scanfacts.FileEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.in("file-entries", run, true); err != nil {
		return err
	}
	if s.failEntries != nil {
		return s.failEntries
	}
	s.entries = append(s.entries, entries...)
	return nil
}

func (s *recordSink) AddWarning(_ context.Context, run scanfacts.Run, w scanfacts.Warning) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.in("warning", run, false); err != nil {
		return false, err
	}
	if s.failWarnings != nil {
		return false, s.failWarnings
	}
	for _, have := range s.warnings {
		if have == w {
			return false, nil
		}
	}
	s.warnings = append(s.warnings, w)
	return true, nil
}

func (s *recordSink) MarkWarningsLost(_ context.Context, run scanfacts.Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.in("warnings-lost", run, false); err != nil {
		return err
	}
	s.lost = true
	return nil
}

// snapshot is a copy of what the sink holds, for a test to read.
func (s *recordSink) snapshot() sinkData {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.sinkData
	c.calls = append([]string(nil), s.calls...)
	c.results = append([]scanfacts.NewResult(nil), s.results...)
	c.leftOut = append([]scanfacts.LeftOut(nil), s.leftOut...)
	c.entries = append([]scanfacts.FileEntry(nil), s.entries...)
	c.warnings = append([]scanfacts.Warning(nil), s.warnings...)
	c.slow = map[string]scanfacts.SlowHost{}
	for k, v := range s.slow {
		c.slow[k] = v
	}
	return c
}

// startTestScan starts a scan of p in o's record sink by its run, as StartScan does before its worker runs (begin:
// the previous scan's pictures and what HOPS held for it go first), and answers the key the scan's steps are known
// by (its run's), for a test that runs those steps (probeHost and the like) itself. Starting another replaces it,
// as in the tables.
func startTestScan(t *testing.T, o *Orchestrator, p ScanParams) string {
	t.Helper()
	sinkOf(t, o) // a record sink, so the test reads what the scan wrote
	job := scanJob{params: p}
	if _, err := o.begin(&job); err != nil {
		t.Fatal(err)
	}
	return job.key
}

// scanToEnd runs a network scan of p through StartScan (the route's entry) and waits for its worker to end; it
// answers the scan's key and what o's record sink holds then, which must be the scan, ended.
func scanToEnd(t *testing.T, o *Orchestrator, p ScanParams) (string, sinkData) {
	t.Helper()
	run, err := o.StartScan(p)
	return endOf(t, o, run, err)
}

// checkToEnd runs a file check of plan through StartFileCheck (the route's entry) and waits for its worker to
// end, as scanToEnd.
func checkToEnd(t *testing.T, o *Orchestrator, plan *FilePlan) (string, sinkData) {
	t.Helper()
	run, err := o.StartFileCheck(plan)
	return endOf(t, o, run, err)
}

// endOf waits for the worker of the scan run started (err: it didn't) to end, and answers its key and what o's
// record sink holds: that scan, ended (never still running), with the scan slot free again.
func endOf(t *testing.T, o *Orchestrator, run scanfacts.Run, err error) (string, sinkData) {
	t.Helper()
	if err != nil {
		t.Fatalf("the scan didn't start: %v", err)
	}
	o.wg.Wait() // its worker has ended
	d := sinkOf(t, o).snapshot()
	if d.scan == nil || d.token != run.Token || d.state == "" || d.state == StateRunning {
		t.Fatalf("after its worker ended the latest scan is %+v (%q), want this one, ended", d.scan, d.state)
	}
	if !o.Reserve() {
		t.Fatal("the scan slot wasn't freed when the scan ended")
	}
	o.Release()
	return runKey(run.Token), d
}

// sinkResults are the results o's latest scan wrote, as the tables hold them, in the order written.
func sinkResults(t *testing.T, o *Orchestrator) []scanfacts.NewResult {
	t.Helper()
	return sinkOf(t, o).snapshot().results
}

// leftOutWhy is l with only its reason's values (the machine and port cleared), to compare with a want.
func leftOutWhy(l scanfacts.LeftOut) scanfacts.LeftOut {
	l.Host, l.HostName, l.Port, l.Path = "", "", 0, ""
	return l
}

// sinkLeftOut are the addresses o's latest scan left out, as the tables hold them.
func sinkLeftOut(t *testing.T, o *Orchestrator) []scanfacts.LeftOut {
	t.Helper()
	return sinkOf(t, o).snapshot().leftOut
}

// sinkGateway is the gateway record in o's record sink (nil: none written).
func sinkGateway(t *testing.T, o *Orchestrator) *scanfacts.Gateway {
	t.Helper()
	return sinkOf(t, o).snapshot().gateway
}

// sinkSlow is the slow machines in o's record sink, by address.
func sinkSlow(t *testing.T, o *Orchestrator) map[string]scanfacts.SlowHost {
	t.Helper()
	return sinkOf(t, o).snapshot().slow
}

func (s *recordSink) Detectors(context.Context) ([]scanfacts.Detector, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "detectors")
	if s.failDetectors != nil {
		return nil, s.failDetectors
	}
	return append([]scanfacts.Detector(nil), s.defs...), nil
}

// defOf is a switched-on detector of yours with id, name, ports and one rule.
func defOf(id int64, name string, ports []int, kind, value string) scanfacts.Detector {
	return scanfacts.Detector{ID: id, Changed: true, Name: name, Confidence: ConfidenceHigh, Enabled: true, Ports: ports,
		Rules: map[string][]string{kind: {value}}}
}

// countCalls is how many times s was asked for name.
func countCalls(s *recordSink, name string) int {
	n := 0
	for _, c := range s.snapshot().calls {
		if c == name {
			n++
		}
	}
	return n
}
