package store

import (
	"context"
	"database/sql"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// ScanSink is the scan engine's Sink: each fact goes into the latest-scan tables (scan.go) as it is found.
type ScanSink struct{ DB *sql.DB }

var _ scanfacts.Sink = ScanSink{}

func (s ScanSink) Start(ctx context.Context, n NewScan) (Run, error) { return StartScan(ctx, s.DB, n) }

func (s ScanSink) Progress(ctx context.Context, run Run, done, total int) error {
	return SetScanProgress(ctx, s.DB, run, done, total)
}

func (s ScanSink) Finish(ctx context.Context, run Run, e ScanEnd) (bool, error) {
	return FinishScan(ctx, s.DB, run, e)
}

func (s ScanSink) FailUnfinished(ctx context.Context, kind string, at int64) (bool, error) {
	return FailUnfinished(ctx, s.DB, kind, at)
}

func (s ScanSink) Unfinished(ctx context.Context) (bool, error) {
	return ScanUnfinished(ctx, s.DB)
}

func (s ScanSink) Clear(ctx context.Context) error { return ClearScan(ctx, s.DB) }

func (s ScanSink) AddResult(ctx context.Context, run Run, r NewResult) (int64, error) {
	return AddResult(ctx, s.DB, run, r)
}

func (s ScanSink) SetResultDomain(ctx context.Context, run Run, id int64, link string, dc DomainCheck) (bool, string, error) {
	return SetResultDomain(ctx, s.DB, run, id, link, dc)
}

func (s ScanSink) AddLeftOut(ctx context.Context, run Run, l LeftOut) error {
	return AddLeftOut(ctx, s.DB, run, l)
}

func (s ScanSink) SetGateway(ctx context.Context, run Run, g Gateway) error {
	return SetGateway(ctx, s.DB, run, g)
}

func (s ScanSink) SetSlowHost(ctx context.Context, run Run, h SlowHost) error {
	return SetSlowHost(ctx, s.DB, run, h)
}

func (s ScanSink) AddFileEntries(ctx context.Context, run Run, entries []FileEntry) error {
	return AddFileEntries(ctx, s.DB, run, entries)
}

func (s ScanSink) AddWarning(ctx context.Context, run Run, w Warning) (bool, error) {
	return AddWarning(ctx, s.DB, run, w)
}

func (s ScanSink) MarkWarningsLost(ctx context.Context, run Run) error {
	return MarkWarningsLost(ctx, s.DB, run)
}

func (s ScanSink) Detectors(ctx context.Context) ([]Detector, error) { return ReadDetectors(ctx, s.DB) }
