package store

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Applying a staged restore at start, before the database is opened (design §4.5 step 2; plan phase 3.6b).

// The steps a restore's apply goes through, for the admin's words when one fails.
const (
	RestoreStepConvert = "convert" // converting an older backup to this HOPS's form
	RestoreStepCarry   = "carry"   // carrying today's backups, pins and facts into it
	RestoreStepSwap    = "swap"    // putting it in place of today's database
)

// RestoreStepFailed is a step of the apply that failed; Err says why. Nothing was swapped.
type RestoreStepFailed struct {
	Step string
	Err  error
}

func (e *RestoreStepFailed) Error() string { return e.Step + ": " + e.Err.Error() }
func (e *RestoreStepFailed) Unwrap() error { return e.Err }

// RestoreApplied is what ApplyRestore did, for the admin.
type RestoreApplied struct {
	database.RestoreResult
	// Converted: the backup was in an older form, converted (Form) with Listed lines of changes.
	Converted *RestoreConversion
	// Carry is what the carry couldn't bring or found missing (nil when no restore was applied at this start).
	Carry *CarryResult
	// At is when it was applied (HOPS's clock, ms).
	At int64
}

// Applied: the restored data is in place.
func (r *RestoreApplied) Applied() bool {
	return r.Outcome == database.OutcomeApplied || r.Outcome == database.OutcomeRecoveredApplied
}

// ApplyRestore applies a restore staged in dataDir (none: nothing happens) for this HOPS (release), before
// the database is opened. A failure that leaves HOPS able to run on its data is a *database.StagedNotUsable
// wrapping a *RestoreStepFailed (the staged file set aside); a *database.UnsafeStartError means HOPS must not
// start (the files can't be resolved with certainty: the page says which and what to do).
func ApplyRestore(ctx context.Context, dataDir, release string, fetch Fetch) (*RestoreApplied, error) {
	live := LiveDBPath(dataDir)
	out := &RestoreApplied{At: hopstime.NowMillis()}
	prepare := func(pending string) error {
		conv, err := ConvertRestored(ctx, pending, dataDir, release, fetch, out.At)
		if err != nil {
			return &RestoreStepFailed{Step: RestoreStepConvert, Err: err}
		}
		if conv.Form != "" || conv.Earlier {
			out.Converted = conv
		}
		res, err := Carry(ctx, pending, live, filepath.Join(dataDir, newPicturesDir))
		if err != nil {
			return &RestoreStepFailed{Step: RestoreStepCarry, Err: err}
		}
		out.Carry = res
		return nil
	}
	r, err := database.RecoverAndApplyRestoreWith(live, prepare)
	out.RestoreResult = r
	if err != nil {
		var step *RestoreStepFailed
		var unsafe *database.UnsafeStartError
		if !errors.As(err, &step) && !errors.As(err, &unsafe) {
			err = &RestoreStepFailed{Step: RestoreStepSwap, Err: err}
		}
	}
	return out, err
}
