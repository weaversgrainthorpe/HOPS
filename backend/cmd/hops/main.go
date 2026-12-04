package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/syslogsend"
	"github.com/weaversgrainthorpe/HOPS/internal/updatecheck"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// setLogLevel sets the log level, installing the logger on first use.
// Accepts: debug, info, warn, error (default on unknown: info).
//
// Records go to stderr as text (journald gets everything) and are also kept
// in a small in-memory buffer for Settings › Logs; both are redacted
// (internal/logbuf). HOPS calls this once at startup with "info" before the
// DB is open, then again after the settings service loads with the persisted
// value from `log.level`. It's also wired as a subscriber so admin changes
// take effect immediately.
func setLogLevel(name string) {
	level, ok := logbuf.ParseLevel(name)
	if !ok {
		level = slog.LevelInfo
	}
	logbuf.Install(os.Stderr, level)
}

func main() {
	if !run() {
		return
	}
	// A backup restore asked for a restart: HOPS starts itself again once everything above has
	// closed (database, listeners, background work), so it never depends on a service manager.
	exitAfter, err := restartSelf()
	if err == nil && exitAfter {
		os.Exit(0)
	}
	// Exit non-zero so a service manager (systemd Restart=on-failure, Docker, NSSM) restarts us.
	// 75 = EX_TEMPFAIL, "transient failure, please retry".
	slog.Warn("could not restart HOPS in place; exiting for the service manager to restart it", "error", err)
	os.Exit(75)
}

// run is HOPS from start to a clean shutdown; true means a restart was requested.
func run() bool {
	// Start with INFO; the level is reset to the persisted value once the
	// settings service has loaded (a few lines below).
	setLogLevel("info")

	// Command line flags — only bootstrap-level options are CLI flags.
	// Everything user-configurable (port, where HOPS listens, log level,
	// rate limit, trusted proxies, timeouts, upload caps, etc.) is set in
	// the admin GUI under /api/settings. --host is kept only as an
	// emergency override of Settings › Global settings › Server › Listen on
	// (existing service files and the test harnesses pass it): when given,
	// it decides where HOPS listens and the settings page says so.
	dataDir := flag.String("data", "", `Data directory for the database, backups and uploads (default: a "data" folder next to the hops program)`)
	// Dev-only flags (--frontend) exist only in `-tags dev` builds.
	applyDevFlags := registerDevFlags()
	host := flag.String("host", "", "Emergency override: the address to listen on (e.g. 127.0.0.1), in place of Listen on in Settings › Global settings › Server. Leave it out to use that setting.")
	flag.Usage = usage
	flag.Parse()

	if err := checkDataDirArg(*dataDir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	// `hops reset-password` is a one-shot command on the data folder; --data
	// may come before it or after it.
	if flag.Arg(0) == resetPasswordCommand {
		os.Exit(runResetPassword(*dataDir, flag.Args()[1:], os.Stdout, os.Stderr))
	}
	// `hops unpack-backup <file.db.gz>`: a compressed backup, unpacked beside it (Task 187).
	if flag.Arg(0) == unpackBackupCommand {
		os.Exit(runUnpackBackup(flag.Args()[1:], os.Stdout, os.Stderr))
	}
	// Anything else left over is a mistake (a mistyped command): say so
	// rather than start a second server.
	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", flag.Arg(0))
		flag.Usage()
		os.Exit(2)
	}

	if *dataDir == "" {
		d, err := defaultDataDir()
		if err != nil {
			slog.Error("cannot work out where the hops program is, so there is no default data folder; start it with --data <folder>", "error", err)
			os.Exit(1)
		}
		*dataDir = d
		// Never hide existing data behind a new, empty database: if the
		// default folder has none but HOPS 2's default place does, say where
		// it is and wait, creating nothing.
		cwd, _ := os.Getwd()
		exe, _ := os.Executable()
		if old := v2DataElsewhere(d, cwd, exe); old != "" {
			msg := fmt.Sprintf("no HOPS database in %s (the default data folder), but there is one in %s, where HOPS 2 kept it; start HOPS with --data %s to use it", d, old, old)
			slog.Error("refusing to start with a new, empty database", "error", msg)
			fmt.Fprintln(os.Stderr, msg)
			runSafeMode(&config.Config{BindHost: *host, DataDir: d}, &database.UnsafeStartError{
				Msg:   msg,
				Lead:  "HOPS 3 keeps its data in a \"data\" folder next to the program, and there is no database there. There is one where HOPS 2 kept it, so HOPS has not started with a new, empty one.",
				Files: []string{filepath.Join(old, "hops.db")},
				Steps: []string{"1. Start HOPS with --data " + old + " (for a service, add it to the command line in the service file)."},
			})
			return false
		}
	}

	// Initialize configuration
	cfg := &config.Config{
		BindHost: *host,
		DataDir:  *dataDir,
	}

	applyDevFlags()

	// Validate config before doing any work
	if err := cfg.Validate(); err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	// Ensure data directory exists
	if err := os.MkdirAll(cfg.DataDir, 0755); err != nil { // #nosec G301 -- data dir for non-secret files (icons, backgrounds); HOPS is the only service user, accepted in triage
		slog.Error("failed to create data directory", "error", err)
		os.Exit(1)
	}

	// A restore staged by the Backups page is applied now, before the
	// database is opened (never under an open WAL connection). A failure
	// leaves the current data in place and is shown to the admin as a notice.
	// The data rework (phase 3.1): in a dev build, the batch-3 switch converts hops.db to the new tables
	// (dashboards are read from them) and hands the areas not yet switched a copy of the old database; any
	// other build shows the page saying it can't run yet, until phase 3.12 (rework_switch_*.go).
	storeDB, upgradeOutcome, started := reworkStart(cfg)
	if !started {
		return false
	}
	defer storeDB.Close()
	// The one database the old code opens (and its one backup manager, the router's too: cfg.DBPath).
	dbPath := cfg.DBPath()
	backupManager := openBackupManager(dbPath)
	if err := database.SweepStaleTempFiles(dbPath); err != nil {
		slog.Warn("startup sweep", "component", "backup", "error", err)
		backupManager.RecordTempFilesLeft(err) // said on Settings › Backups and as a notice, never only logged
	}
	if api.LookOnly(cfg) {
		// The same for the working files of the new storage's backups (before the start-up backup makes its own).
		if err := store.SharedBackups(storeDB, cfg.DataDir).SweepBackupTemps(); err != nil {
			slog.Warn("startup sweep of the backups folder", "component", "backup", "error", err)
			backupManager.RecordTempFilesLeft(err)
		}
	}
	// The restore's revision floor also covers writes made after it was
	// staged: read from the outgoing database before it is replaced.
	database.RaiseFloorFromOutgoing(dbPath)
	res, err := database.RecoverAndApplyRestore(dbPath)
	var unsafe *database.UnsafeStartError
	switch {
	case errors.As(err, &unsafe):
		// Never open the database here: that would create an empty one and
		// serve it as real data. Serve the help page instead (every route
		// 503), and stay up so the service manager doesn't restart-loop.
		slog.Error("refusing to start", "component", "backup", "error", err)
		fmt.Fprintln(os.Stderr, err.Error())
		runSafeMode(cfg, unsafe)
		return false
	case err != nil:
		slog.Error("the staged restore could not be applied; running on the current data", "component", "backup", "error", err)
		backupManager.RecordRestoreFailure(err)
	}
	if res.JournalLeft != "" {
		backupManager.RecordJournalLeft(res.JournalLeft)
	}
	switch res.Outcome {
	case database.OutcomeApplied:
		slog.Info("applied the staged restore", "component", "backup")
	case database.OutcomeRecoveredApplied:
		slog.Warn("a restore interrupted by a crash or stop was completed at this start", "component", "backup")
		backupManager.RecordRestoreRecovery(res.Outcome)
	case database.OutcomeUndone:
		slog.Warn("a restore interrupted by a crash or stop was undone; running on the data from before it", "component", "backup")
		backupManager.RecordRestoreRecovery(res.Outcome, res.Detail)
	}

	// After a restore: install the uploaded backup's own images and bring
	// back from the attic what the restored data uses; anything
	// still missing is a visible notice. Without a restore this only clears
	// the restore's marker. Before the database is opened (read-only here).
	backupManager.AfterRestore(res.Outcome == database.OutcomeApplied || res.Outcome == database.OutcomeRecoveredApplied)

	// Open the database, changing none of its data yet.
	db, err := database.Open(dbPath)
	if err != nil {
		slog.Error("failed to initialize database", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	backupManager.SetLiveDB(db)

	// The first start of a newer HOPS takes a pinned safety backup before
	// anything is migrated or converted (Task 199, tenet 9). If it can't be
	// made, a notice says so for this whole run, the conversions that need it
	// are refused (below), and the next start tries again.
	upgrade := takeUpgradeBackup(backupManager, db, version.String())

	// Bring the tables up to this HOPS's (additive: HOPS can't run without them).
	if err := database.Migrate(db, dbPath); err != nil {
		slog.Error("failed to initialize database", "error", err)
		os.Exit(1)
	}
	// After a restore: no sign-in comes back with it, the restored data goes through the one-time copy
	// of outside pictures, and the backup's backgrounds list goes back.
	if res.Outcome == database.OutcomeApplied || res.Outcome == database.OutcomeRecoveredApplied {
		backupManager.FinishRestoreAtStart(db)
	}

	// Create automatic backup on startup. Run async (once the router is up,
	// so rotation uses the configured retention) so a large DB or slow
	// filesystem doesn't block server boot. A failure is recorded by the
	// backup manager and shown to the admin as a notice until a backup
	// succeeds; success is logged at INFO.
	startupBackup := func() error {
		path, err := backupManager.CreateBackupWithDB(db, database.StartupReason)
		if err != nil {
			return err
		}
		slog.Info("startup backup created", "component", "backup", "path", path)
		return nil
	}

	// Bring the stored config to this build's form (archived + verified,
	// all-or-nothing). Before anything is converted a protected backup is
	// taken, so it holds the data as it was (the rollback path to v2.2.1 for
	// HOPS 2 data, to 3.1.0 for a 3.0/3.1 layout); rotation never deletes it
	// (see DEPLOY.md). At an upgrade it is the safety backup taken above,
	// "pre-upgrade-to-<release>", before the tables changed. If that backup fails nothing is converted. A bad
	// document is NOT fatal: the failure is logged at ERROR and handed to the
	// router so the UI can say so, and the next start tries again.
	preMigrationBackup := preMigrationBackupFunc(backupManager, db, upgrade, version.String())
	migration, backedUp, err := configdoc.MigrateWithBackup(db, preMigrationBackup)
	if err != nil {
		slog.Error("config migration could not run", "error", err)
		os.Exit(1)
	}
	// This HOPS has now run on the data (not after a failed safety backup:
	// the next start tries again).
	recordVersionRan(backupManager, db, upgrade, version.String())

	// After a restore: raise the restored dashboards' revisions past the
	// highest one before it, so an editor left open elsewhere can't save over
	// the restore (database/revision_floor.go). Only on data in this build's
	// form; otherwise the floor waits for a start where the conversion works.
	if !migration.Failed {
		if n, ferr := database.ApplyRevisionFloor(db, dbPath); ferr != nil {
			slog.Error("restore: could not raise the restored dashboards' revisions", "component", "backup", "error", ferr)
			backupManager.RecordRevisionFloorFailure(ferr)
		} else if n > 0 {
			slog.Info("restore: raised the restored dashboards' revisions past the ones before it", "component", "backup", "dashboards", n)
		}
	}

	// HOPS 3.2 adds its sample dashboards once to data that already has a
	// config (a fresh install was seeded with them): only on data in this
	// build's form. A failure adds nothing; it is shown as a notice (below)
	// and the next start tries again.
	var sampleAddErr error
	// Not after a failed safety backup before the upgrade either: that start changes no data (Task 199). Nor in
	// the look-only preview (dev builds; owner, 2026-11-30): the store's upgrade brought the data over, and an
	// added Sample would show on old-code screens only.
	if !migration.Failed && upgrade.Err == nil && !api.LookOnly(cfg) {
		added, err := database.AddSampleOnce(db)
		switch {
		case err != nil:
			slog.Error("could not add the 3.2 sample dashboards; the next start tries again", "component", "config", "error", err)
			sampleAddErr = err
		case added.Added:
			slog.Info("added the 3.2 sample dashboards (once)", "component", "config", "dashboards", added.Names)
		}
	}

	// The settings: the one settings row of the new storage, read into memory once (store.LiveSettings). A
	// row that can't be read never becomes "every default": HOPS shows the can't-start page instead (the
	// reason is the signed-in admin's alone).
	settingsSvc, err := store.OpenSettings(context.Background(), storeDB)
	if err != nil {
		detail := ""
		var f *store.Failure
		if errors.As(err, &f) {
			detail = f.Detail()
		}
		slog.Error("couldn't read HOPS's settings at start-up", "component", "settings", "error", err, "detail", detail)
		program, _ := os.Executable() // "" when it can't be told: the steps then say "hops"
		runSafeMode(cfg, settingsUnreadableAtStart(cfg.DataDir, program))
		return false
	}
	for _, v := range settingsSvc.Snapshot().Unusable() {
		// Said on Settings › Global settings (the row's note) and in a sticky notice too; the default is in use meanwhile.
		slog.Warn("a saved setting can't be used; HOPS uses its default until it is saved again", "component", "settings", "key", v.Key, "stored", v.Stored)
	}

	// The HOPS time zone (tenet 13): the saved one, else the computer's; a change applies at once.
	hopstime.Apply(settingsSvc.Text(settings.KeyTimeZone))
	settingsSvc.Subscribe(settings.KeyTimeZone, func() {
		st := hopstime.Apply(settingsSvc.Text(settings.KeyTimeZone))
		slog.Info("time zone updated", "component", "settings", "zone", st.Name)
	})

	// Apply the persisted log level and subscribe to live changes.
	setLogLevel(settingsSvc.Text(settings.KeyLogLevel))
	settingsSvc.Subscribe(settings.KeyLogLevel, func() {
		level := settingsSvc.Text(settings.KeyLogLevel)
		setLogLevel(level)
		slog.Info("log level updated", "component", "settings", "level", level)
	})

	// Send logs to the admin's own syslog server: off until turned on in
	// Settings › Global settings › Send logs to a syslog server; every change
	// applies at once. The logger hands each record to the sender's bounded
	// queue (never blocking); the sender logs its own problems locally only.
	hostname, err := os.Hostname()
	if err != nil {
		slog.Warn("cannot read this computer's name; syslog lines carry - as their host name", "component", "syslog", "error", err)
	}
	syslogSender := syslogsend.New(hostname)
	syslogSender.Apply(api.SyslogConfig(settingsSvc))
	syslogSender.Start()
	// The lines logged since this start, before the sender existed (a restore
	// applied, refusals, migrations), are sent too when sending is on: queued
	// from the log buffer atomically with connecting the sink, so none is
	// missed or sent twice. (Backfill does nothing when sending is off; turning
	// it on later sends only new lines.)
	logbuf.Shared().SetSinkWithBacklog(syslogSender.Enqueue, syslogSender.Backfill)
	// At shutdown: stop queueing, then send what waits for up to 2 seconds;
	// anything left is logged here as not sent (Stop).
	defer syslogSender.Stop()
	defer logbuf.Shared().SetSink(nil)
	for _, key := range api.SyslogKeys {
		settingsSvc.Subscribe(key, func() { syslogSender.Apply(api.SyslogConfig(settingsSvc)) })
	}

	// Initialize auth service
	authService := auth.NewService(db)

	// Start session cleanup routine (every hour). The returned `wait`
	// blocks until the goroutine actually exits — defer it AFTER the
	// stop-channel close so an in-flight cleanup tick can finish
	// before the deferred db.Close() above runs.
	sessionCleanupStop := make(chan struct{})
	waitSessionCleanup := authService.StartCleanupRoutine(1*time.Hour, sessionCleanupStop)
	defer waitSessionCleanup()
	defer close(sessionCleanupStop)

	// Initialize status checker — interval/timeout come from settings, with
	// live updates wired so changes apply without a restart.
	statusChecker := status.NewChecker(db, settingsSvc)
	statusChecker.Start()
	defer statusChecker.Stop()

	// Initialize the discovery orchestrator. Start() runs the one-time
	// startup recovery pass (running or pending scans a restart left → failed,
	// Store.MarkOrphanedScans); Stop()
	// signals every in-flight scan to abort and waits for clean exit.
	discoveryStore := discovery.NewStore(db)
	discoveryOrch := discovery.NewOrchestrator(discoveryStore, settingsSvc)
	discoveryOrch.Start()
	defer discoveryOrch.Stop()
	// Record which built-in each customised detector was copied from. On
	// failure the rows stay flagged "updated in this version" (fail-safe).
	if err := discoveryOrch.StampOverrideBases(); err != nil {
		slog.Error("discovery: could not record the built-in version behind customised detectors; they will show as updated in this version",
			"component", "discovery", "error", err)
	}

	// Initialize API router
	startTime := time.Now()
	apiRouter, router := api.NewRouter(db, authService, cfg, settingsSvc, startTime, discoveryStore, discoveryOrch, migration)
	apiRouter.SetStore(storeDB)
	apiRouter.SetUpgradeOutcome(upgradeOutcome)
	apiRouter.SetSampleAddProblem(sampleAddErr)
	apiRouter.SetStatusHealth(statusChecker.Health)
	apiRouter.SetSyslog(syslogSender)
	apiRouter.SetLinkScanner(statusChecker)
	// About HOPS: the latest release on GitHub (Settings › Global settings › Server can turn it off).
	apiRouter.SetVersionCheckClient(updatecheck.DefaultClient())
	defer apiRouter.Stop()

	// A restart from Settings › Global settings › Restart HOPS changes no data: no start-up backup,
	// so clicking it never pushes older automatic backups out by rotation.
	fromSettings := safemode.TakeRestartMark(cfg.DataDir, time.Now())
	if fromSettings {
		if res.Outcome == database.OutcomeApplied || res.Outcome == database.OutcomeRecoveredApplied {
			// The waiting restore was applied by this restart (its safety backup was taken when it was staged).
			slog.Info("restarted from Settings (Restart HOPS): applied the waiting restore; no start-up backup", "component", "backup")
		} else {
			slog.Info("restarted from Settings (Restart HOPS): no start-up backup, nothing changed", "component", "backup")
		}
	}
	// The safety backup before an upgrade (or a conversion) made at this start
	// is this start's backup: one upgrade makes one. An existing copy reused
	// isn't (review 1, M1): the start-up backup is still made.
	// Not in the look-only preview (dev builds; owner, 2026-11-30): nothing can change there, and the store's
	// upgrade took the safety backup before the upgrade; its clean-ups wait too (api.NewRouter), so it deletes
	// no backup. The banner on Settings says changes are switched off.
	if api.LookOnly(cfg) {
		// The preview's data is in the new tables: its start-up backup is the backup service's (phase 3.6a), made
		// in the background like the old one, and shown on Settings › Backups if it fails.
		backups := store.SharedBackups(storeDB, cfg.DataDir)
		switch {
		case fromSettings:
			// Restart HOPS changes no data: no start-up backup (logged above).
		case backups.MadeSinceStart(store.BackupBeforeUpgrade):
			slog.Info("the safety backup before the upgrade is this start's backup", "component", "backup")
		default:
			backups.MarkStartupPending()
			go func() {
				made, err := backups.Make(context.Background(), store.BackupStartup, "")
				if err != nil {
					slog.Warn("failed to create startup backup", "component", "backup", "error", err)
					return
				}
				slog.Info("startup backup created", "component", "backup", "name", made.Backup.FileName)
			}()
		}
	} else if !(upgrade.Made || (backedUp && upgrade.Reason == "")) && !fromSettings {
		backupManager.MarkStartupBackupPending() // the Backups page says a backup is being made now
		go func() {
			if err := startupBackup(); err != nil {
				slog.Warn("failed to create startup backup", "component", "backup", "error", err)
			}
		}()
	}

	// Configure HTTP server. Port, Listen on and the timeouts come from
	// settings — changing them in the GUI applies after a restart (the
	// server has already bound by the time a setting change would arrive).
	// --host, when given, overrides Listen on. If the saved address can't be
	// used, HOPS goes back to the last one that worked and says so.
	ln, serving, err := openListener(cfg.DataDir, cfg.BindHost, settingsSvc.Int(settings.KeyServerPort), settingsSvc.Text(settings.KeyServerListen))
	if err != nil {
		slog.Error("server failed to start", "error", err)
		os.Exit(1)
	}
	apiRouter.SetServing(serving)
	addr := ln.Addr().String()
	srv := &http.Server{
		Handler:           router,
		ReadHeaderTimeout: time.Duration(settingsSvc.Int(settings.KeyHTTPReadHeaderTimeoutSeconds)) * time.Second,
		ReadTimeout:       time.Duration(settingsSvc.Int(settings.KeyHTTPReadTimeoutSeconds)) * time.Second,
		WriteTimeout:      time.Duration(settingsSvc.Int(settings.KeyHTTPWriteTimeoutSeconds)) * time.Second,
		IdleTimeout:       time.Duration(settingsSvc.Int(settings.KeyHTTPIdleTimeoutSeconds)) * time.Second,
	}

	// Helper links and run event streams never end on their own: close
	// them when shutdown starts, so it doesn't wait out its timeout.
	srv.RegisterOnShutdown(apiRouter.CloseStreams)

	slog.Info("server starting",
		"version", version.Full(),
		"addr", addr,
		"data_dir", cfg.DataDir,
	)

	// Start server in a goroutine so we can listen for shutdown signals
	serverErr := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	// Wait for interrupt signal, server error, or API-initiated
	// shutdown request (issued by handlers like backup-restore that
	// need the process to recycle so the new on-disk DB takes effect).
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	restartRequested := false
	select {
	case err := <-serverErr:
		slog.Error("server failed to start", "error", err)
		os.Exit(1)
	case sig := <-stop:
		slog.Info("received shutdown signal", "signal", sig.String())
	case <-apiRouter.ShutdownRequested():
		restartRequested = true
		slog.Info("API requested a restart — shutting down, then starting again")
	}

	// Graceful shutdown: stop accepting new requests, wait up to 30s for in-flight requests
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("graceful shutdown failed", "error", err)
	} else {
		slog.Info("server shut down cleanly")
	}

	return restartRequested
}

// runSafeMode serves the "HOPS can't start safely" page on the last port
// HOPS used until SIGINT/SIGTERM. The database is never opened. If the port
// can't be bound, it logs that and still waits (no restart loop).
func runSafeMode(cfg *config.Config, unsafe *database.UnsafeStartError) {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	host := cfg.BindHost
	if _, listen, ok := safemode.LastAddr(cfg.DataDir); ok && host == "" {
		host = settings.ListenHost(listen)
	}
	addr := net.JoinHostPort(host, strconv.Itoa(safemode.Port(cfg.DataDir)))
	// The admin signs in against the data folder's database, through a private copy (owner, 2026-11-30,
	// "Read-only sign-in"); with none there, no one can, and the page says the log says why.
	if db := filepath.Join(cfg.DataDir, "hops.db"); unsafe.DB == "" && exists(db) {
		unsafe.DB = db
	}
	if err := safemode.Serve(ctx, addr, unsafe, safeModeSignIn(unsafe.DB)); err != nil {
		slog.Error("could not serve the recovery page; HOPS stays stopped until you fix the files (see the error above)", "addr", addr, "error", err)
		<-ctx.Done()
	}
	slog.Info("stopped (recovery page)")
}

// safeModeSignIn is the safe-mode page's share of the normal sign-in: its limit on tries a minute and the client
// address behind the trusted proxies, both as saved in Settings (read through a private copy of db); a setting
// that can't be read is its default (20 a minute; no proxy trusted), and the log says so.
func safeModeSignIn(db string) safemode.Options {
	limit, trusted := signInDefaultLimit, []string(nil)
	if db != "" {
		// Data in the new form: the one settings row and the trusted proxies' own table, read by the store.
		newForm := false
		err := safemode.WithPrivateCopy(db, func(c *sql.DB) error {
			var n int
			if err := c.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'settings'`).Scan(&n); err != nil || n == 0 {
				return err
			}
			newForm = true
			s, err := store.ReadSettings(context.Background(), c)
			if err != nil {
				return err
			}
			limit = s.Int(settings.KeyAuthLoginRateLimitPerMin)
			trusted, err = store.TrustedProxies(context.Background(), c)
			return err
		})
		switch {
		case err != nil:
			slog.Warn("safe mode: couldn't read the sign-in limit and the trusted proxies; using the default limit and trusting none", "component", "safemode", "error", err)
			limit, trusted = signInDefaultLimit, nil
		case !newForm:
			limit, trusted = oldFormSignIn(db)
		}
	}
	nets := api.ParseTrustedProxies(trusted)
	return safemode.Options{
		Limiter:  api.NewRateLimiter(limit, time.Minute),
		ClientIP: func(r *http.Request) string { return api.ClientIPBehind(r, nets) },
	}
}

// oldFormSignIn is the same two settings from data the upgrade hasn't converted (its app_settings table).
func oldFormSignIn(db string) (limit int, trusted []string) {
	limit = signInDefaultLimit
	if v, found, err := safemode.ReadSetting(db, settings.KeyAuthLoginRateLimitPerMin); err != nil {
		slog.Warn("safe mode: couldn't read the sign-in limit; using its default", "component", "safemode", "error", err)
	} else if n, convErr := strconv.Atoi(v); found && convErr == nil && n > 0 {
		limit = n
	}
	if v, found, err := safemode.ReadSetting(db, settings.KeyProxyTrustedCIDRs); err != nil {
		slog.Warn("safe mode: couldn't read the trusted proxies; trusting none", "component", "safemode", "error", err)
	} else if found && v != "" {
		if err := json.Unmarshal([]byte(v), &trusted); err != nil {
			slog.Warn("safe mode: the saved trusted proxies can't be read; trusting none", "component", "safemode", "error", err)
			trusted = nil
		}
	}
	return limit, trusted
}

// signInDefaultLimit is the sign-in's limit on tries a minute when none is saved (its setting's default).
const signInDefaultLimit = 20

// settingsUnreadableAtStart is the can't-start page for a settings row HOPS couldn't read (the why is the
// signed-in admin's alone). Its steps are the one by-hand restore HOPS documents for a database that can't
// be used: a backup is a compressed file with no admin password in it, so it is unpacked with
// `hops unpack-backup`, moved in as hops.db, and given a password with `hops reset-password`. hops.db is
// kept first: only its settings couldn't be read, and everything else is still in it. program is the HOPS
// program's own path ("" when it can't be told: the steps then say "hops").
func settingsUnreadableAtStart(dataDir, program string) *database.UnsafeStartError {
	if program == "" {
		program = "hops"
	}
	db := filepath.Join(dataDir, "hops.db")
	backups := filepath.Join(dataDir, "backups")
	return &database.UnsafeStartError{
		Msg:   "HOPS couldn't read its settings from its database, so it has not started",
		Lead:  "HOPS couldn't read its settings from its database, so it has not started: running on its defaults would ignore the port, the sign-in limits and everything else you set. HOPS's log says what couldn't be read.",
		Files: []string{db},
		Steps: []string{
			"1. Restart HOPS the way you installed it (for a service on Linux: sudo systemctl restart hops). A database that was busy for a moment reads fine at the next start.",
			"2. If this page comes back, put back a backup by hand. First stop HOPS, and copy " + db + " somewhere safe: your dashboards and pictures are still in it.",
			"3. On the computer that runs HOPS, open a terminal (on Windows: PowerShell) and unpack the newest backup, the newest file ending in .db.gz in " + backups + ": run " + program + " " + unpackBackupCommand + " followed by that file's full name. It writes a file beside it with the same name, starting unpacked- and ending in .db, and changes nothing else.",
			"4. In " + dataDir + ", move hops.db somewhere else, with hops.db-wal and hops.db-shm if they are there. Then move the unpacked file into " + dataDir + " and rename it hops.db.",
			"5. A backup holds no admin password. In the same terminal, run " + program + " " + resetPasswordCommand + " and note the user name and the temporary password it prints.",
			"6. Start HOPS and sign in with them. HOPS asks you to choose a new password.",
		},
	}
}
