package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// The one check of the built-in Sample (phase 3.12 b5g): putSampleTx, the one way the Sample is ever put (a fresh
// install, a factory reset, the upgrade's one-time add), run into an empty database of the schema in memory and then
// rolled back. It is the same rule set as theirs because it is their code: the Sample passes it exactly when a factory
// reset or a fresh install could put it back. Start-up runs it for its notice (api sample_check.go), and the factory
// reset and the fresh install run it before they change or make anything, so their refusal says what is really wrong.

// ErrSampleBroken marks a Sample that the save rules refuse: a fault in this build, not in anyone's data. Any other
// error from SampleProblem is a check that couldn't be done.
var ErrSampleBroken = errors.New("the built-in Sample fails the save rules")

// SampleProblem is nil when the built-in Sample passes the save rules (above). Its pictures folder is dataDir's, as
// every Sample put uses (the Sample's pictures are all HOPS's own, so nothing is written there).
func SampleProblem(ctx context.Context, dataDir string) error {
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		return failure(sampleCheckFailed, "opening the database in memory", err)
	}
	defer func() { _ = db.Close() }() // in memory: nothing is kept
	db.SetMaxOpenConns(1)             // one connection holds the one database in memory
	if err := Create(ctx, db); err != nil {
		return failure(sampleCheckFailed, "making the tables in memory", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return failure(sampleCheckFailed, "starting the check", err)
	}
	pics := NewPictures(filepath.Join(dataDir, newPicturesDir))
	add := &Adder{p: pics, ctx: ctx, tx: tx}
	_, _, perr := putSampleTx(ctx, tx, add, 0)
	add.closed = true
	_ = tx.Rollback() // a check only: nothing it put is kept
	pics.finish(ctx, db, add.pending, false)
	if perr != nil {
		return &Failure{What: sampleCheckFailed, Technical: "the built-in Sample: " + technicalOf(perr),
			Err: errors.Join(ErrSampleBroken, perr)}
	}
	return nil
}

// sampleCheckFailed is SampleProblem's own words; its callers say what it means for them.
const sampleCheckFailed = "HOPS couldn't check its built-in Sample dashboards"

// sampleBrokenToDo is what the admin can do about a Sample this build can't put: nothing but report it.
const sampleBrokenToDo = plainerr.FaultInHOPS + ": please report it" + plainerr.ReportWithLogs

// SampleProblem is the package's SampleProblem for this service's data folder (the router's start-up check).
func (s *BackupService) SampleProblem(ctx context.Context) error {
	return SampleProblem(ctx, s.dataDir)
}
