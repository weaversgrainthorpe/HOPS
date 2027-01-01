package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"modernc.org/sqlite"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/backupname"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// HOPS's start, the same in every build: a restore staged on Settings › Backups is applied first,
// before hops.db is opened (store.ApplyRestore); then the data's form decides the rest. An empty data folder (or one
// given only a few settings before its first start, as the test harness writes the port) becomes a new install
// (store.FreshInstall; the admin is told when backups from before are beside it: store.StartedAsNewNotice); data an
// older HOPS left is upgraded (upgradeAtStart: the safety backup, then the conversion, all or nothing); data already in
// this HOPS's form has its version checked (newFormVersionCheck) and its start-up tidy (store.Upgrade's tidyAtStart). A
// database HOPS can't open, data it can't read, data a newer HOPS wrote and a build with no release number are refused on
// the "can't start" page, nothing changed. hops.db is the one database: nothing else is
// copied or opened.

// startData runs the start for cfg's data folder: the open database, and what the upgrade left to say. ok false: HOPS
// can't start safely and has served the page that says why until it was stopped.
func startData(cfg *config.Config) (storeDB *sql.DB, out api.UpgradeOutcome, restored restoreAtStart, ok bool) {
	ctx := context.Background()
	restored, unsafe := applyRestoreAtStart(ctx, cfg.DataDir, version.String(), fetchOutsidePicture)
	if unsafe != nil {
		slog.Error("refusing to start", "component", "backup", "error", unsafe.Msg)
		runSafeMode(cfg, unsafe)
		return nil, out, restored, false
	}
	st, err := startIn(ctx, cfg.DataDir, version.String(), hopstime.NowMillis(), fetchOutsidePicture)
	if err != nil {
		restored.log()
		unsafe := restored.onPage(databaseNotOpened(cfg.DataDir, err))
		slog.Error("refusing to start", "component", "database", "error", unsafe.Msg, "technical", err)
		if len(unsafe.Steps) > 1 {
			// With a damaged database nobody can sign in on the page, so the log is where the admin reads the steps: as they are
			// typed, since a log line puts a \ before each " and \ in it.
			fmt.Fprintln(os.Stderr, strings.Join(unsafe.Steps, "\n"))
		}
		runSafeMode(cfg, unsafe)
		return nil, out, restored, false
	}
	if st.Unsafe != nil {
		restored.log()
		slog.Error("refusing to start", "component", "upgrade", "error", restored.onPage(st.Unsafe).Msg)
		if st.Store != nil {
			_ = st.Store.Close() // HOPS stops here: nothing to keep open
		}
		runSafeMode(cfg, st.Unsafe)
		return nil, out, restored, false
	}
	// The restored database is checked by the check at start (api SetUpgradeOutcome), and what it finds is a line of
	// the restore's report.
	return st.Store, st.Outcome, restored, true
}

// The start-up steps slowStepAhead names, for the log while the "HOPS is updating" page is shown.
const (
	stepRestore       = "applying the restore waiting on Settings › Backups"
	stepConvert       = "converting data an older HOPS left"
	stepReleaseChange = "the safety backup before the upgrade to this release"
)

// slowStepAhead names the start-up step ahead that can take noticeable time, "" when none (a normal start never
// shows the "HOPS is updating" page): a restore staged on Settings › Backups (an older backup is converted first,
// and fetches its pictures from other addresses), data in an older form (converted, with the same fetches), or
// data a different release last ran (its safety backup first; Task 199). A restore an earlier start undid, whose file
// couldn't be set aside, isn't one that waits (restoreswap.StateUndone). Read only, changing nothing: data it
// can't read is "" (the start then refuses at once, on the "can't start safely" page).
func slowStepAhead(ctx context.Context, dir, running string) string {
	live := store.LiveDBPath(dir)
	if exists(restoreswap.PendingRestorePath(live)) && !restoreswap.JournalSays(live, restoreswap.StateUndone) {
		return stepRestore
	}
	if !exists(live) {
		return ""
	}
	uri, err := sqlitefile.URI(live, "mode=ro")
	if err != nil {
		return ""
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return ""
	}
	defer func() { _ = db.Close() }() // only read
	form, err := store.FindForm(ctx, db)
	switch {
	case err != nil || form == store.FormEmpty:
		return ""
	case form != store.FormNew:
		return stepConvert
	case version.Release(running) == "":
		return "" // a build with no release number takes no safety backup (upgradeAtStart)
	}
	f, err := store.ReadDataFacts(ctx, db)
	if err != nil {
		return ""
	}
	if c, err := version.CompareRelease(running, f.LastRunVersion); err != nil || c > 0 {
		return stepReleaseChange
	}
	return ""
}

// applyRestoreAtStart applies a restore staged in dir (store.ApplyRestore). The restored data brings its admin
// row, with the password chosen for the restore, which signing in reads.
//
// unsafe: HOPS must not start (the files can't be resolved with certainty).
func applyRestoreAtStart(ctx context.Context, dir, running string, fetch store.Fetch) (restoreAtStart, *safemode.UnsafeStartError) {
	var out restoreAtStart
	a, err := store.ApplyRestore(ctx, dir, running, fetch)
	var unsafe *safemode.UnsafeStartError
	if errors.As(err, &unsafe) {
		return out, unsafe
	}
	out.Applied, out.Err = a, err
	return out, nil
}

// started is what the start did.
type started struct {
	Store   *sql.DB
	Outcome api.UpgradeOutcome
	// Unsafe: HOPS can't use the data (it couldn't be read, a newer HOPS wrote it, or its upgrade or new install was
	// refused), so it serves only the page that says why.
	Unsafe *safemode.UnsafeStartError
}

// openLiveDB opens hops.db and says whether SQLite took WAL (sqlitefile.OpenNoting); a test fakes its answer.
var openLiveDB = sqlitefile.OpenNoting

// startIn is the start in dir, for running at now. err: hops.db can't be opened (databaseNotOpened is then what
// the admin is told).
func startIn(ctx context.Context, dir, running string, now int64, fetch store.Fetch) (started, error) {
	path := store.LiveDBPath(dir)
	var st started
	db, wal, err := openLiveDB(path)
	if err != nil {
		return st, err
	}
	st.Store = db
	var startedAsNew []store.NewNotice
	form, err := store.FindForm(ctx, db)
	if (err == nil && form == store.FormEmpty) || (err != nil && store.SettingsFirst(ctx, db)) {
		// Looked for before this start writes anything: a database emptied by accident looks the same as a first start,
		// but it has backups from before beside it (Task 8.39).
		found, lookErr := store.BackupsFromBefore(dir)
		// A new install, with the settings written before the first start kept. One that can't be made changes
		// nothing, and the page says why.
		if ferr := store.FreshInstall(ctx, db, dir, running, now); ferr != nil {
			st.Unsafe = refusedStart(dir, path, upgradeFailed(ferr))
			return st, nil
		}
		logNewInstall(running, found, lookErr)
		if n, ok := store.StartedAsNewNotice(found, lookErr, now); ok {
			startedAsNew = append(startedAsNew, n)
		}
		form, err = store.FindForm(ctx, db)
	}
	if err != nil {
		// Data HOPS can't read or doesn't know: refused, nothing changed.
		st.Unsafe = refusedStart(dir, path, upgradeFailed(err))
		return st, nil
	}
	out, refused := upgradeAtStart(ctx, db, dir, running, safetyBackupFor(db, path, running), fetch, now)
	if refused != nil {
		// The start ends here, on the page, in the refusal's own words. Older data is still in its older form, with no
		// settings this HOPS can start on (review R26-1: never "HOPS couldn't read its settings", which is what opening
		// them would say). Data in this HOPS's form was refused as a newer HOPS's, or as its safety backup couldn't be
		// made: the page says HOPS didn't change it, so nothing that writes in it may start (Task 9.18).
		st.Unsafe = refusedStart(dir, path, refused)
		return st, nil
	}
	st.Outcome = out
	st.Outcome.Notices = append(st.Outcome.Notices, startedAsNew...)
	if !wal {
		// A fact of this start (3.1 said it too): the admin is told while it lasts; a later start that gets WAL says nothing.
		st.Outcome.SlowSavingFolder = filepath.Dir(path)
	}
	return st, nil
}

// logNewInstall is the log's line for a new install: a warning when backups from before are beside it (found), or when
// HOPS couldn't look for them (lookErr), as the admin's notice says.
func logNewInstall(running string, found int, lookErr error) {
	about := []any{"component", "upgrade", "release", version.Release(running)}
	switch {
	case lookErr != nil:
		slog.Warn("made a new install: the data folder held no dashboards, and HOPS couldn't look in its backups folder for backups from before",
			append(about, "error", lookErr)...)
	case found > 0:
		slog.Warn("made a new install: the data folder held no dashboards, but its backups folder holds backups from before",
			append(about, "backups", found)...)
	default:
		slog.Info("made a new install", about...)
	}
}

// safetyBackupFor is the upgrade's safety backup of older data in db (at path) before the upgrade to running: pinned,
// made once (a stopped try's is used again), every automatic clean-up held while it is made.
func safetyBackupFor(db *sql.DB, path, running string) store.SafetyBackup {
	return func(context.Context) (string, error) {
		made, _, err := store.OldSafetyBackup(db, path, upgradeReason(running))
		if err == nil {
			// Made at this start, or a stopped earlier try's used again: either way it is this upgrade start's
			// backup, and main makes no start-up backup beside it (one upgrade start, one backup; f1 ruling 3).
			store.SharedBackups(db, filepath.Dir(path)).NoteSafetyBackupOfOlderData()
		}
		return filepath.Base(made), err
	}
}

// upgradeReason is the safety backup's reason before the upgrade to running: its release number
// ("pre-upgrade-to-3.2.0" for 3.2.0-dev.12.…).
func upgradeReason(running string) string {
	if r := version.Release(running); r != "" {
		return backupname.UpgradeReason(r)
	}
	return backupname.UpgradeReason(running)
}

// byHand is how the "can't start" pages say to do something by hand, on each system. stop has how to start HOPS again too: what to
// do in between is said after it, and often ends with that.
type byHand struct {
	stop, restart string
	terminal      string // where a line is typed
	thenStop      string // after "stop HOPS" and "Start HOPS", when it has been said where to type
	thenStart     string
}

// HOPS's service on a Mac, as `hops install` makes it, and the lines that stop and start it (DEPLOY-DETAILS.md › Mac, under
// Running as a system service). Stopped with that line, it stays off until it is started or the Mac restarts.
const (
	macService   = "lan.hops.server"
	macStopLine  = "sudo launchctl bootout system/" + macService
	macStartLine = "sudo launchctl bootstrap system /Library/LaunchDaemons/" + macService + ".plist"
)

func howByHand(goos string) byHand {
	switch goos {
	case "darwin":
		const window = "open Terminal (press Cmd+Space, type terminal and press Return)"
		const theService = " HOPS the way you installed it (for the Mac service " + macService + ": " + window + ", and type "
		const password = "; if a line asks for a password, type your Mac's: nothing shows as you type it)"
		return byHand{
			stop:     "Stop" + theService + macStopLine + "; to start that service after that, type " + macStartLine + password,
			restart:  "Restart" + theService + "sudo launchctl kickstart -k system/" + macService + password,
			terminal: window,
		}
	case "windows":
		const window = `open PowerShell as administrator (click Start, type powershell, click "Run as administrator" on the right, then click Yes)`
		return byHand{
			stop: "Stop HOPS the way you installed it (for the Windows service HOPS server: " + window + ", and type Stop-Service " + serviceName +
				"; to start that service after that, type Start-Service " + serviceName + ")",
			restart:  "Restart HOPS the way you installed it (for the Windows service HOPS server: " + window + ", and type Restart-Service " + serviceName + ")",
			terminal: window, thenStop: " (Stop-Service " + serviceName + ")", thenStart: " (Start-Service " + serviceName + ")",
		}
	}
	return byHand{
		stop:     "Stop HOPS the way you installed it (for a service on Linux: sudo systemctl stop hops; to start that service after that, type sudo systemctl start hops)",
		restart:  "Restart HOPS the way you installed it (for a service on Linux: sudo systemctl restart hops)",
		terminal: "open a terminal",
	}
}

var (
	stopHOPS    = howByHand(runtime.GOOS).stop
	restartHOPS = howByHand(runtime.GOOS).restart
)

var startsThisHOPS = regexp.MustCompile(`; to start that service after that, type [^;)]+`)

// stopForANewerHOPS is b's stop without the line that starts the service again, as that service is this older HOPS.
func stopForANewerHOPS(b byHand) string { return startsThisHOPS.ReplaceAllString(b.stop, "") }

// refusedStart is the "can't start" page for a start that can't use the data in dir (its database at path), for f: what
// happened as its lead, and its step, then the request for a report when f asks for one. Settings isn't open
// on that page, so it names no Settings page, and the report says where HOPS's log is. For this HOPS's own data in a damaged
// database, the steps are those to put a backup back by hand, as when that database can't be opened (databaseNotOpened).
func refusedStart(dir, path string, f *store.UpgradeFailure) *safemode.UnsafeStartError {
	step := "1. " + restartHOPS + "."
	switch {
	case f.Kind == store.UpgradeFailNewer:
		// Never "replace" data a newer HOPS wrote (review 2, N7).
		step = "1. " + stopForANewerHOPS(howByHand(runtime.GOOS)) + ", then start the newer HOPS that last used this data folder (" + dir +
			") again. Nothing in it was changed."
	case f.ToDo != "":
		step = "1. " + stopHOPS + ". " + strings.TrimSuffix(f.ToDo, ".") + "."
	}
	steps := []string{step}
	if f.ToDo == store.DamagedToDoThisHOPS {
		program, _ := os.Executable() // "" when it can't be told: the steps then say "hops"
		steps = settingsUnreadableAtStart(dir, program).Steps
	}
	if f.AsksForReport() {
		steps = append(steps, "2. "+plainerr.ReportOnStartPage+".")
	}
	return &safemode.UnsafeStartError{
		Msg:   f.Plain(), // its technical words are logged where it failed
		Lead:  "HOPS can't start: " + strings.TrimSuffix(f.What, ".") + ".",
		Files: []string{path},
		Steps: steps,
	}
}

// databaseNotOpened is the "can't start" page for a database in dir that can't be opened, for err: damaged, not allowed, or
// anything else, each said as what it is. Its Msg is for HOPS's log, which is all the admin can read when the database can't
// be read: what is wrong, that nothing was deleted, and what to do first.
func databaseNotOpened(dir string, err error) *safemode.UnsafeStartError {
	if whole, err := filepath.Abs(dir); err == nil {
		dir = whole // as the steps have it
	}
	path := store.LiveDBPath(dir)
	f := &store.UpgradeFailure{Kind: store.UpgradeFailUnreadable, What: "it couldn't open its database",
		ToDo: "Start HOPS again to try once more. If it happens again, " + plainerr.DataFolderCheckAtStartFor(err)}
	putBack := false // the steps are those to put a backup back by hand
	switch {
	case dbcheck.MeansDamage(err):
		f.What = "its database is damaged"
		f.ToDo = damagedWithNoBackupToUnpack(dir)
		putBack = f.ToDo == ""
	case notAllowed(path, err):
		f.What = "it isn't allowed to open its database"
		f.ToDo = "Check that the account HOPS runs as is allowed to read and change the folder " + dir +
			" and every file in it, " + plainerr.ThenStartAgain
	}
	u := refusedStart(dir, path, f)
	first := strings.TrimPrefix(u.Steps[0], "1. ")
	if putBack {
		program, _ := os.Executable() // "" when it can't be told: the steps then say "hops"
		u.Steps = settingsUnreadableAtStart(dir, program).Steps
		first = "Put a backup back to see your dashboards again: the steps are on the lines below."
	}
	u.Msg = u.Lead + " Nothing was deleted: HOPS keeps its database in " + path + ". " + first
	if exists(path) {
		if serr := safemode.SignInProblem(path); serr != nil {
			slog.Warn("nobody can sign in on the 'can't start' page: the password can't be read from the database", "component", "safemode", "error", serr)
			u.NoSignIn = true
		}
	}
	return u
}

// damagedWithNoBackupToUnpack is what to do about the damaged database in dir when its backups folder has nothing that the steps
// to put a backup back by hand can unpack: a file ending in .db.gz, as HOPS makes them since 3.2.0. The older HOPS's backups (.db)
// are for the HOPS before, or there are none at all, or no backups folder yet. "": there is one, or HOPS couldn't look, so those
// steps are shown.
func damagedWithNoBackupToUnpack(dir string) string {
	folder := filepath.Join(dir, store.BackupsFolder)
	entries, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("couldn't look in the backups folder, so the 'can't start' page shows the steps to put a backup back", "component", "database", "error", err)
		return ""
	}
	older := false
	for _, e := range entries {
		switch name := e.Name(); {
		case !e.Type().IsRegular():
		case strings.HasSuffix(name, backupname.CompressedSuffix):
			return ""
		case strings.HasPrefix(name, backupname.Prefix) && strings.HasSuffix(name, backupname.Suffix):
			older = true
		}
	}
	if older {
		return "The backups in " + folder + " are all from an older HOPS. " + store.DamagedToDoOlderHOPS
	}
	return "There is no backup in " + folder + " to put your dashboards back with. You can start a new HOPS: take the first 3 steps " +
		store.BackByHandUnder + ". They keep the damaged database. If you have a backup somewhere else, such as one you downloaded, " +
		"add it to the new HOPS and restore it there"
}

// notAllowed: err, from opening the database at path, is that HOPS may not read or change it. SQLite says only that it
// "can't open" a file it has no rights to, as it says of a file it can't open for another reason, so the system is asked.
func notAllowed(path string, err error) bool {
	var se *sqlite.Error
	if errors.As(err, &se) && se.Code()&0xff == 8 { // SQLITE_READONLY
		return true
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		f, err := os.OpenFile(p, os.O_RDWR, 0) // #nosec G304 -- the data folder's own database, named by HOPS
		if errors.Is(err, fs.ErrPermission) {
			return true
		}
		if err == nil {
			_ = f.Close() // nothing was written
		}
	}
	return false
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
