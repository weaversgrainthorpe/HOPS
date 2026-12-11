package scanfacts

import "context"

// Sink takes what a scan finds, one fact at a time, for the latest scan (store.ScanSink writes it into the
// tables). Every write but Start and FailUnfinished names its Run, and is refused with ErrScanReplaced once a
// newer scan started or the scan was cleared, so an old worker can never write into a new scan; a scan's
// findings are refused with ErrScanFinished once it has ended. Any other error is a write that failed: the
// engine says so on the scan, never quietly.
type Sink interface {
	// Start removes the previous scan in a write of its own, leaving this one as failed to start
	// (FailNotStarted), then marks it running. An error means the scan didn't start: either nothing changed
	// (the removal failed, and the previous scan is still there, as old as it was) or the tables hold only
	// this scan, failed to start, and no results (R3). The first is an error that is ErrNothingChanged
	// (errors.Is); any other error is the second.
	Start(ctx context.Context, n NewScan) (Run, error)
	Progress(ctx context.Context, run Run, done, total int) error
	// Finish writes how the scan ended, only while it still runs; it answers whether it did.
	Finish(ctx context.Context, run Run, e ScanEnd) (bool, error)
	// FailUnfinished marks the latest scan failed with kind (restarted, stopped) when it is still running.
	FailUnfinished(ctx context.Context, kind string, at int64) (bool, error)
	// Unfinished answers whether the latest scan is still running (a read: nothing changes).
	Unfinished(ctx context.Context) (bool, error)
	// Clear empties the latest scan (Clear on Settings › Discovery), in one write: an error means nothing changed.
	// Every later write of the run it held is refused (ErrScanReplaced).
	Clear(ctx context.Context) error
	AddResult(ctx context.Context, run Run, r NewResult) (int64, error)
	// SetResultDomain writes result id's domain check; with a link, the link and the check change together,
	// only when no tile has the row's link (it answers whether they did; an Added row is left as it is, and its
	// answer carries the name its tile was given: the name typed in Edit…, else HOPS's, else its address).
	SetResultDomain(ctx context.Context, run Run, id int64, link string, dc DomainCheck) (changed bool, tile string, err error)
	AddLeftOut(ctx context.Context, run Run, l LeftOut) error
	SetGateway(ctx context.Context, run Run, g Gateway) error
	SetSlowHost(ctx context.Context, run Run, h SlowHost) error
	AddFileEntries(ctx context.Context, run Run, entries []FileEntry) error
	// AddWarning adds a warning once (also to a finished scan); it answers whether it was new.
	AddWarning(ctx context.Context, run Run, w Warning) (bool, error)
	MarkWarningsLost(ctx context.Context, run Run) error
	// Detectors is every detector definition (yours and the built-ins you changed, enabled or not), read
	// once per scan, all or nothing: an error means none could be read.
	Detectors(ctx context.Context) ([]Detector, error)
}
