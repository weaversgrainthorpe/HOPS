package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// A fresh install, made directly on the new tables: what a brand-new HOPS starts with, in one
// transaction, all or nothing. It is the same data a fresh start made before (the old form's fresh data, then the
// start-up upgrade: TestFreshInstallIsTodaysFreshStart compares the two, table by table):
//   - every table of the schema, with its seeds (the settings row: HOPS's defaults);
//   - the settings written into the data folder before the first start (the one bootstrap HOPS has before its GUI is
//     up: the test harness writes the port, time zone and sign-in limit into an empty hops.db as the old app_settings
//     rows): each is kept as if saved on Settings › Global settings, by the setting's own check (one at its default
//     is stored as not chosen, as the upgrade's decision 6 stores it), and their old table goes. One the check
//     refuses, or HOPS doesn't know, refuses the whole install: never quietly dropped or changed;
//   - the fresh admin (admin, the password to change at the first sign-in), as the upgrade makes it;
//   - the Sample 3.2 and Admin tools 3.2 dashboards, put as every Sample add puts them (putSampleTx), and with them
//     the thin rows of the built-in icons and backgrounds they use. Not marked "added": the one-time add is only
//     ever due after an upgrade of a released HOPS's data, which a fresh install has none of;
//   - the record that the upgrade's tidy of old files is done (a fresh data folder has none, and a folder made
//     later is never taken for one);
//   - data_facts: the release that ran, and status tracking from now.
//
// It raises no notice: a fresh install has nothing to tell (one made beside backups from before is said by the start:
// started_as_new.go). It takes no backup: there is no data to keep.

// freshInstallFailed is a fresh install that couldn't be made; it is said on the start-up page (Settings isn't open).
const (
	freshInstallLead = "HOPS couldn't make its database for a new install"
	freshInstallWhat = freshInstallLead + ", so nothing was made"
	freshInstallToDo = "Start HOPS again; if it keeps happening, " + plainerr.DataFolderCheckAtStart
	// freshInstallFailed is the whole words, for the steps that make a Failure (newInstallRefused says them apart).
	freshInstallFailed = freshInstallWhat + ". " + freshInstallToDo
	// freshInstallSampleBroken: this build's built-in Sample can't be put (SampleProblem), so no start can make one.
	freshInstallSampleBroken = freshInstallLead + ": the built-in Sample dashboards in this build can't be put in, so " +
		"nothing was made. " + plainerr.FaultInHOPS + ". " + plainerr.ReportOnStartPage
	// seedRefusedLead begins a fresh install refused for a setting written before the first start (seedRefused).
	seedRefusedLead = "HOPS couldn't make a new install: the setting "
	seedRefusedToDo = "Start HOPS with an empty data folder, then set it on Settings › Global settings"
)

// freshInstallNotEmpty: the database holds data, which a fresh install never replaces.
const (
	freshInstallNotEmptyToDo = "Start HOPS again"
	freshInstallNotEmpty     = "HOPS didn't make a new install: its database already holds data, so nothing was " +
		"changed. " + freshInstallNotEmptyToDo
)

// newInstallRefused is a new install's failure as the can't-start page says it (review 3.12 W10): what failed and
// what to do said apart, so the page says the step once, as its step. err's words are one of the new install's own
// (FreshInstall), each ending in its step.
func newInstallRefused(err error) error {
	var uf *UpgradeFailure
	var f *Failure
	if err == nil || errors.As(err, &uf) || !errors.As(err, &f) {
		return err
	}
	for _, todo := range []string{plainerr.RoomWhenFull(freshInstallToDo, f.Err), seedRefusedToDo, freshInstallNotEmptyToDo,
		plainerr.ReportOnStartPage} {
		if what, ok := strings.CutSuffix(f.What, ". "+todo); ok {
			return &UpgradeFailure{Kind: UpgradeFailNewInstall, What: what, ToDo: todo, Technical: f.Technical, Err: f.Err}
		}
	}
	return err
}

// FreshInstall makes db, the database of the data folder dataDir, a fresh install for the running release at now
// (above). db is empty, or holds only settings written before the first start (SettingsFirst); anything else is
// refused, nothing changed. An error says, in plain words, why nothing was made.
func FreshInstall(ctx context.Context, db *sql.DB, dataDir, release string, now int64) error {
	return newInstallRefused(freshInstall(ctx, db, dataDir, release, now))
}

func freshInstall(ctx context.Context, db *sql.DB, dataDir, release string, now int64) error {
	if version.Release(release) == "" {
		return &UpgradeFailure{Kind: UpgradeFailVersion, What: upgradeVersionWhat, ToDo: upgradeVersionToDo,
			Technical: fmt.Sprintf("version %q has no release number", release)}
	}
	seeds, err := settingsFirst(ctx, db)
	if err != nil {
		return err
	}
	if err := SampleProblem(ctx, dataDir); err != nil { // the one Sample check, before anything is made
		what := freshInstallFailed
		if errors.Is(err, ErrSampleBroken) {
			what = freshInstallSampleBroken
		}
		return &Failure{What: what, Technical: "checking the built-in Sample: " + technicalOf(err), Err: err}
	}
	pics := NewPictures(filepath.Join(dataDir, newPicturesDir))
	err = pics.withPicturesAs(ctx, db, freshInstallFailed, "the fresh install", func(tx *sql.Tx, add *Adder) error {
		return freshInstallTx(ctx, tx, add, release, seeds, now)
	})
	// Its own words, whatever step failed (an inner step's, such as the conversion's or a save's, would be wrong here); the
	// cause stays in the chain and in Details.
	var f *Failure
	if err == nil || (errors.As(err, &f) && (strings.HasPrefix(f.What, freshInstallLead) || strings.HasPrefix(f.What, seedRefusedLead))) {
		return err
	}
	return &Failure{What: plainerr.RoomWhenFull(freshInstallFailed, err), Technical: "the fresh install: " + technicalOf(err), Err: err}
}

// freshInstallTx is the fresh install's one transaction.
func freshInstallTx(ctx context.Context, tx *sql.Tx, add *Adder, release string, seeds []settingSeed, now int64) error {
	if err := replaceTables(ctx, tx); err != nil { // the settings written first are in seeds: their table goes
		return err
	}
	for _, s := range seeds {
		col, arg, err := checkedSetting(s.key, s.value)
		if d, _ := definitionFor(s.key); err == nil && sameSetting(d, s.value, d.Default) {
			arg = nil // at its default: not chosen, so HOPS's default applies (and a later release's), as decision 6
		}
		if err == nil {
			err = writeSettingIn(ctx, tx, s.key, col, arg)
		}
		if err != nil {
			return seedRefused(s, err)
		}
	}
	if err := freshAdminIfNone(ctx, tx); err != nil {
		return err
	}
	if _, _, err := putSampleTx(ctx, tx, add, 0); err != nil {
		return err
	}
	if _, err := MarkDoneOnce(ctx, tx, onceOldFilesTidied, now); err != nil {
		return err
	}
	if err := WriteDataFacts(ctx, tx, DataFacts{LastRunVersion: release, StatusTrackingSinceAt: now}); err != nil {
		return err
	}
	return keysSound(ctx, tx)
}

// settingSeed is one setting written before the first start, as the old app_settings row held it.
type settingSeed struct{ key, value string }

// seedRefused is the fresh install refused for the setting written first that HOPS can't keep: which one, why (its
// own check's words), and what to do. Nothing was made.
func seedRefused(s settingSeed, err error) *Failure {
	why := "HOPS doesn't have that setting"
	var r *Refused
	if errors.As(err, &r) {
		why = strings.TrimSuffix(r.What, ".")
	}
	return &Failure{What: seedRefusedLead + settingLabel(s.key) + " written into its " +
		"data folder before the first start can't be used (" + why + "), so nothing was made. " + seedRefusedToDo,
		Technical: fmt.Sprintf("the setting written first %s = %q: %s", s.key, s.value, technicalOf(err)), Err: err}
}

// SettingsFirst: db holds nothing but what a settings write before the first start makes (the old app_settings
// table, as the test harness writes the port): a fresh install, made by FreshInstall with those settings kept.
// Anything else HOPS can't read is never filled with fresh data.
func SettingsFirst(ctx context.Context, db *sql.DB) bool {
	seeds, err := settingsFirst(ctx, db)
	return err == nil && seeds != nil
}

// settingsFirst is what db holds for a fresh install: nothing (nil), or only settings written before the first
// start (each row, syslog's server first, as a later syslog setting needs it). Anything else is refused.
func settingsFirst(ctx context.Context, db *sql.DB) ([]settingSeed, error) {
	var settingsTable, other int
	err := db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE name = 'app_settings'), count(*) FILTER (WHERE name <> 'app_settings')
FROM sqlite_master WHERE type IN ('table', 'view', 'trigger') AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`).Scan(&settingsTable, &other)
	switch {
	case err != nil:
		return nil, failure(freshInstallFailed, "reading which tables the database holds", err)
	case other > 0:
		return nil, &Failure{What: freshInstallNotEmpty, Technical: fmt.Sprintf("%d tables other than app_settings", other)}
	case settingsTable == 0:
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT key, value FROM app_settings ORDER BY key = ? DESC, key`, settings.KeySyslogServer)
	if err != nil {
		return nil, failure(freshInstallFailed, "reading the settings written before the first start", err)
	}
	defer func() { _ = rows.Close() }() // read-only; an error reading is returned by rows.Err below
	seeds := []settingSeed{}
	for rows.Next() {
		var s settingSeed
		if err := rows.Scan(&s.key, &s.value); err != nil {
			return nil, failure(freshInstallFailed, "reading the settings written before the first start", err)
		}
		seeds = append(seeds, s)
	}
	if err := rows.Err(); err != nil {
		return nil, failure(freshInstallFailed, "reading the settings written before the first start", err)
	}
	return seeds, nil
}
