package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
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
	// BackupMadeAt is when the backup restored was made (ms), 0 when not known: a failure's words name it by it.
	BackupMadeAt int64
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
		out.BackupMadeAt = StagedBackupMadeAt(ctx, live)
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

// RestoreFailedWords are the admin's words for a restore the start couldn't apply (ApplyRestore's error that
// isn't an *database.UnsafeStartError), to follow "Couldn't restore the backup … when HOPS restarted (…): ": which
// step failed and why, that HOPS runs on the data it had, what to do, and where the backup's unpacked copy is (3.6b
// reviews S6, browser S6).
func RestoreFailedWords(err error) string {
	step := RestoreStepSwap
	var sf *RestoreStepFailed
	if errors.As(err, &sf) {
		step = sf.Step
	}
	why, report := restoreWhy(err)
	if step == RestoreStepConvert && why != restoreConvertNoAdmin {
		// The conversion's own words are the upgrade's ("The upgrade stopped …"): not this restore's. Its cause is
		// in the Details; the step says what failed.
		why, report = "", true
	} else if step == RestoreStepConvert {
		report = false
	}
	words := map[string]string{
		RestoreStepConvert: "HOPS couldn't convert it from the older HOPS that made it to the form HOPS uses now",
		RestoreStepCarry:   "HOPS couldn't bring today's backups, notices and settings into it",
		RestoreStepSwap:    "HOPS couldn't put it in place of today's data",
	}[step]
	if why != "" {
		words += ": " + why
	}
	words += ". HOPS is running on the data it had before"
	switch {
	case report || (why == "" && step == RestoreStepConvert):
		words += ". Please report the problem, with the Details below, at " + reportAt
	case why == "":
		words += ". Restart HOPS from Settings › Global settings, then click Restore on the backup again"
	}
	var nu *database.StagedNotUsable
	if errors.As(err, &nu) {
		switch {
		case nu.KeptAs != "":
			words += ". The backup's unpacked copy is listed below as the restore that failed, with Download and Delete"
		case nu.SetAsideErr != nil:
			words += ". HOPS couldn't set the backup's unpacked copy aside (" + plainerr.Reason(nu.SetAsideErr) +
				"), so it may try this restore again at the next start"
		}
	}
	return words
}

// reportAt is where to report a problem (the address the can't-start page gives).
const reportAt = "github.com/weaversgrainthorpe/HOPS/issues"

// restoreWhy is the reason inside err's plain words ("" when they only say it failed), and whether they ask for
// a report.
func restoreWhy(err error) (why string, report bool) {
	var p interface{ Plain() string }
	if !errors.As(err, &p) {
		return "", false
	}
	why = strings.TrimSuffix(strings.TrimSpace(p.Plain()), ".")
	switch why {
	case carryFailed, restoreConvertFailed:
		return "", why == restoreConvertFailed
	}
	why = strings.Replace(why, ", so nothing was restored", "", 1)
	if w, ok := strings.CutSuffix(why, "Please report the problem, with the Details"); ok {
		why, report = strings.TrimRight(strings.TrimSpace(w), "."), true
	}
	return why, report
}

// RestoreFailedDetail is the technical cause of a restore the start couldn't apply, for the log and the Details
// the admin sees beside the words (3.6b review S5): the step, then the innermost technical text.
func RestoreFailedDetail(err error) string {
	step := RestoreStepSwap
	var sf *RestoreStepFailed
	if errors.As(err, &sf) {
		step = sf.Step
	}
	var d interface{ Detail() string }
	if errors.As(err, &d) {
		return step + ": " + d.Detail()
	}
	return step + ": " + err.Error()
}

// maxNamed is how many pictures the restore's words name; the rest are counted.
const maxNamed = 10

// RestoreNotes are the admin's words for what an applied restore couldn't bring as it was ("" when nothing):
// an older backup converted, pictures removed or missing, today's facts that couldn't be carried.
func (r *RestoreApplied) RestoreNotes() string {
	if r == nil || !r.Applied() {
		return ""
	}
	var parts []string
	if c := r.Converted; c != nil {
		parts = append(parts, "the backup, made by an older HOPS, was converted to the form HOPS uses now")
		if c.NoBackgroundsList {
			// Today's backgrounds list is kept (owner, 2026-12-05: "Keep them, as 3.1 did"); the carry adds it.
			parts = append(parts, "It was made before backups held the backgrounds list, so Settings › Backgrounds keeps "+
				"today's list, and any background the restored dashboards use that wasn't in it is added in the Uploads category")
		}
		if len(c.Removed) > 0 {
			parts = append(parts, fmt.Sprintf("%s the backup used couldn't be found or copied, so %s removed: %s",
				countOf(len(c.Removed), "picture"), map[bool]string{true: "it was", false: "they were"}[len(c.Removed) == 1],
				named(c.Removed)))
		}
	}
	if c := r.Carry; c != nil {
		if len(c.MissingPictures) > 0 {
			parts = append(parts, fmt.Sprintf("%s the restored data uses %s in HOPS's pictures folder, so %s as missing: %s",
				countOf(len(c.MissingPictures), "picture"), map[bool]string{true: "isn't", false: "aren't"}[len(c.MissingPictures) == 1],
				map[bool]string{true: "it shows", false: "they show"}[len(c.MissingPictures) == 1], named(c.MissingPictures)))
		}
		if len(c.UncheckedPictures) > 0 {
			parts = append(parts, fmt.Sprintf("HOPS couldn't look for %s the restored data uses (%s)",
				countOf(len(c.UncheckedPictures), "picture"), plainerr.SeeLogs))
		}
		for _, l := range c.Lost {
			if l.What == "backups" {
				// Every backup comes without its list (the scrub empties it), so the list is empty: said truly, with
				// what to do (3.6b review S3).
				parts = append(parts, "HOPS couldn't read its list of backups from the data it had before, so the files in "+
					"its backups folder are listed at the bottom of Settings › Backups as files that aren't in the list. To "+
					"use one again, click its Download, then add the file with Add a backup from a file")
				continue
			}
			what := groupWords[l.What]
			if what == "" {
				what = l.What
			}
			parts = append(parts, "HOPS couldn't read "+what+" from the data it had before, so the restored data keeps the backup's own")
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "After the restore, " + strings.Join(parts, ". ")
}

func named(list []string) string {
	if len(list) <= maxNamed {
		return strings.Join(list, ", ")
	}
	return strings.Join(list[:maxNamed], ", ") + fmt.Sprintf(" and %d more", len(list)-maxNamed)
}

// CheckRestored checks the restored database at the start that applied it (the 1.6 review; SQLite's quick check):
// damage found is recorded in its health (found by the check at start), so backups are refused and Settings says
// so. The words for the admin: "" when it is sound.
func CheckRestored(ctx context.Context, db *sql.DB, now int64) string {
	problems, err := quickCheck(ctx, db)
	if err != nil {
		return "HOPS couldn't check the restored database when it started (" + plainerr.Reason(err) +
			"): run Check database on Settings › Database"
	}
	if len(problems) == 0 {
		return ""
	}
	detail := strings.Join(problems, "; ")
	if err := RecordDatabaseDamage(ctx, db, now, "start-check", detail); err != nil {
		return "HOPS found damage in the restored database when it started, and couldn't record it (" +
			plainerr.Reason(err) + "): restore another backup on Settings › Backups"
	}
	return "HOPS found damage in the restored database when it started: restore another backup on Settings › Backups"
}
