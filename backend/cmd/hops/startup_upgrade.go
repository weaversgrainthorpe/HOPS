package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// The start-up upgrade: before HOPS serves anything, store.Upgrade converts older data to the tables, after the safety backup, all or nothing. Every way it can end is
// said: a refusal or failure on the start-up page (with whether the safety backup holds a copy, and what to
// do), anything that went wrong after a committed conversion as a notice the admin sees after signing in.
// Never only a log line.

// upgradeAtStart upgrades the data in db (its data folder dir) for running, and says what happened.
func upgradeAtStart(ctx context.Context, db *sql.DB, dir, running string, backup store.SafetyBackup, fetch store.Fetch, now int64) api.UpgradeOutcome {
	if version.Release(running) != "" {
		form, err := store.FindForm(ctx, db)
		if err != nil {
			return failedOutcome(err)
		}
		if form == store.FormNew {
			if out, stop := newFormVersionCheck(ctx, db, dir, running); stop {
				return out
			}
		}
	}
	res, err := store.Upgrade(ctx, db, dir, running, backup, fetch, now)
	out := outcomeOf(res, err)
	if err == nil && !out.Failed && res.Form == store.FormNew {
		if n, ok := recordRunning(ctx, db, running); !ok {
			out.Notices = append(out.Notices, n)
		}
	}
	if !out.Failed {
		out.SampleAddProblem = addSampleAtStart(ctx, db, dir, now)
	}
	return out
}

// addSampleAtStart adds the 3.2 Sample when an upgrade made it due and it isn't added yet (store.AddSampleIfDue: in
// a transaction of its own, after the upgrade's, so a Sample that can't be added never stops HOPS from using the
// converted data). A failure is answered, to be shown for the run (the sample-add notice), and the next start
// tries again.
func addSampleAtStart(ctx context.Context, db *sql.DB, dir string, now int64) error {
	added, err := store.AddSampleIfDue(ctx, db, dir, now)
	var f *store.Failure
	if errors.As(err, &f) {
		// The failure's technical words, not only its plain What: the log says what went wrong, and the page's
		// plain cause (plainerr.Cause, which reads SQLite's words) can find it. Still unwraps to the cause.
		err = fmt.Errorf("%s: %w", f.Detail(), err)
	}
	switch {
	case err != nil:
		slog.Error("could not add the 3.2.0 sample dashboards; the next start tries again", "component", "upgrade", "error", err)
		return err
	case len(added) > 0:
		slog.Info("added the 3.2.0 sample dashboards (once)", "component", "upgrade", "dashboards", added)
	}
	return nil
}

// outcomeOf is what the upgrade's answer means for the admin: a failure on the start-up page; what went
// wrong after a committed conversion as a notice.
func outcomeOf(res *store.UpgradeResult, err error) api.UpgradeOutcome {
	if err != nil {
		return failedOutcome(err)
	}
	var out api.UpgradeOutcome
	if res.Converted {
		slog.Info("converted the data to its new form", "component", "upgrade", "from", res.Form, "listed", res.Listed)
		out.Reported = true // the conversion raised its report (the check at start is a line of it)
	}
	if res.NotRecorded != nil {
		slog.Error("after the upgrade, what went wrong couldn't be listed", "component", "upgrade", "error", res.NotRecorded)
		out.Notices = append(out.Notices, store.NewNotice{Kind: "upgrade-not-recorded", At: hopstime.NowMillis(),
			Detail: res.NotRecorded.Error(), IntoReport: res.Converted})
	}
	if res.TidyNotRecorded != nil {
		slog.Error("couldn't record that the upgrade's tidy-up is done", "component", "upgrade", "error", res.TidyNotRecorded)
		out.Notices = append(out.Notices, store.NewNotice{Kind: "upgrade-tidy-not-recorded", At: hopstime.NowMillis(),
			Detail: res.TidyNotRecorded.Error(), IntoReport: res.Converted})
	}
	return out
}

// The words of the notices and refusals (plain words, R4; what and what to do, R5).
const (
	// safetyBackupFailedText: the safety backup before a release change on data in the new form couldn't be made,
	// so this HOPS doesn't use the data (tenet 9: "if that backup fails, the conversion is refused rather than
	// attempted").
	safetyBackupFailedText = "This HOPS (%s) is newer than the HOPS that last used this data (%s), so it makes a " +
		"safety backup before using it, and that backup couldn't be made: %s. HOPS didn't change your data"
	// unknownRecordText: the value recorded is in HOPS's log only (review 1, finding 16b; fix round 25).
	unknownRecordText = "HOPS couldn't tell which HOPS last used this data, so it makes a safety backup before using " +
		"it, and that backup couldn't be made: %s. HOPS didn't change your data"
	newerDataText = "This data was last used by a newer HOPS (%s), so this HOPS (%s) didn't change it"
)

// newFormVersionCheck is Task 199's version check on the new form, from data_facts: the same release again
// goes ahead; a newer HOPS's data is refused, nothing touched; a release change (or a record HOPS can't read)
// first takes the safety backup, "Before the upgrade", pinned, with the backup service on the new tables, and
// goes ahead only when it was made. stop: refused, out says why.
func newFormVersionCheck(ctx context.Context, db *sql.DB, dir, running string) (api.UpgradeOutcome, bool) {
	f, err := store.ReadDataFacts(ctx, db)
	if err != nil {
		return failedOutcome(err), true
	}
	safety := func() error {
		made, reused, err := store.SharedBackups(db, dir).MakeUnlessCurrent(ctx, store.BackupBeforeUpgrade, version.Release(running))
		switch {
		case err != nil:
		case reused:
			slog.Info("the safety backup an earlier start made still holds the data: no second one", "component", "upgrade", "backup", made.Backup.FileName)
		default:
			slog.Info("made the safety backup before the upgrade", "component", "upgrade", "backup", made.Backup.FileName)
		}
		return err
	}
	c, cerr := version.CompareRelease(running, f.LastRunVersion)
	switch {
	case cerr != nil:
		if err := safety(); err != nil {
			detail := "data_facts.last_run_version " + f.LastRunVersion + ": " + cerr.Error() + "; the safety backup: " + err.Error()
			slog.Error("the safety backup before using this data couldn't be made; HOPS didn't change it", "component", "upgrade", "detail", detail)
			return noSafetyBackup(err, unknownRecordText), true
		}
	case c < 0:
		return newerDataOutcome(running, f.LastRunVersion, "data_facts.last_run_version "+f.LastRunVersion), true
	case c > 0:
		if err := safety(); err != nil {
			detail := "data_facts.last_run_version " + f.LastRunVersion + ", this HOPS " + running + "; the safety backup: " + err.Error()
			slog.Error("the safety backup before using this data couldn't be made; HOPS didn't change it", "component", "upgrade", "detail", detail)
			return noSafetyBackup(err, safetyBackupFailedText, version.Release(running), version.Release(f.LastRunVersion)), true
		}
	}
	return api.UpgradeOutcome{}, false
}

// recordRunning records running as the build that last used the data, when it is another build of the same
// release (Task 199's record, now in data_facts). ok false: it couldn't, and n says so.
func recordRunning(ctx context.Context, db *sql.DB, running string) (n store.NewNotice, ok bool) {
	f, err := store.ReadDataFacts(ctx, db)
	if err == nil && f.LastRunVersion == running {
		return n, true
	}
	if err == nil {
		f.LastRunVersion = running
		err = store.WriteDataFacts(ctx, db, *f)
	}
	if err == nil {
		return n, true
	}
	slog.Error("couldn't record which HOPS uses this data", "component", "upgrade", "error", err)
	return store.NewNotice{Kind: "version-not-recorded", Subject: running, At: hopstime.NowMillis(), Detail: err.Error()}, false
}

func newerDataOutcome(running, last, detail string) api.UpgradeOutcome {
	slog.Error("this data was last used by a newer HOPS; HOPS didn't change it", "component", "upgrade", "running", running, "detail", detail)
	return refusedOutcome(&store.UpgradeFailure{Kind: store.UpgradeFailNewer, What: fmt.Sprintf(newerDataText, last, running),
		ToDo: "Start the newer HOPS again"})
}

// noSafetyBackup is the refusal of data in the new form whose safety backup couldn't be made for err: text says so, about
// these HOPSes and last the reason. HOPS never backs up a damaged database, so with one the way on is to put a backup back.
func noSafetyBackup(err error, text string, about ...any) api.UpgradeOutcome {
	reason, toDo := plainerr.ReasonAtStart(err), startCheck(err)+", "+plainerr.ThenStartAgain
	var damaged *store.DatabaseDamaged
	if errors.As(err, &damaged) || dbcheck.MeansDamage(err) {
		reason, toDo = "HOPS's database is damaged", store.DamagedToDoThisHOPS
	}
	return refusedOutcome(&store.UpgradeFailure{Kind: store.UpgradeFailBackup, What: fmt.Sprintf(text, append(about, reason)...),
		ToDo: toDo, Err: err})
}

// refusedOutcome is a start refused for f, which the caller has logged.
func refusedOutcome(f *store.UpgradeFailure) api.UpgradeOutcome {
	return api.UpgradeOutcome{Failed: true, Plain: f.Plain(), Failure: f}
}

// failedOutcome is a refused or failed upgrade as the start-up page says it: the upgrade's own words.
func failedOutcome(err error) api.UpgradeOutcome {
	var uf *store.UpgradeFailure
	if errors.As(err, &uf) {
		slog.Error("the upgrade didn't happen; HOPS shows why on its start page", "component", "upgrade", "kind", uf.Kind, "error", uf.Detail())
		return api.UpgradeOutcome{Failed: true, Plain: uf.Plain(), Report: uf.AsksForReport(), Failure: uf}
	}
	// Any other error (HOPS's own records unreadable, say): the can't-start words, never a store message's own step,
	// which may point at Settings, refused while the start is (review 3.12 W12). What and the step said apart, so the
	// can't-start page says the step once, as its step (W10).
	slog.Error("the upgrade couldn't run", "component", "upgrade", "error", err)
	uf = &store.UpgradeFailure{Kind: store.UpgradeFailUnreadable, What: "HOPS couldn't check its data before starting, so it didn't change anything",
		ToDo: "Start HOPS again to try once more. If it happens again, " + plainerr.DataFolderCheckAtStartFor(err), Err: err}
	return api.UpgradeOutcome{Failed: true, Plain: uf.Plain(), Failure: uf}
}

// fetchOutsidePicture is the one-time copy's fetch (tenet 10): api.FetchOutsidePicture, the one guarded fetch an
// older file's pictures at other websites are copied in with (the upgrade, a restore and an import).
func fetchOutsidePicture(ctx context.Context, address string, w io.Writer) error {
	return api.FetchOutsidePicture(ctx, address, w)
}

// startCheck is what to check after the safety backup couldn't be made for err, on the can't-start page: the room
// advice only when the disk is full (dispatch 3.6e item 6).
func startCheck(err error) string {
	return plainerr.Capital(plainerr.DataFolderCheckAtStartFor(err))
}
