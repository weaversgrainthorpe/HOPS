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
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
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
	if code, was := runAsService(run); was { // a Windows service: the service manager starts and stops it
		os.Exit(code)
	}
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
	slog.Warn("could not restart HOPS in place; exiting for the service manager to restart it", "error", err)
	os.Exit(restartExitCode)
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
	showVersion := flag.Bool("version", false, "Show the version of this HOPS program, and don't start it")
	flag.Usage = usage
	flag.Parse()

	if *showVersion {
		fmt.Println(version.String())
		return false
	}

	if err := checkDataDirArg(*dataDir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	if run, ok := subcommands[flag.Arg(0)]; ok {
		os.Exit(run(*dataDir, flag.Args()[1:], os.Stdout, os.Stderr))
	}
	// Anything else left over is a mistake (a mistyped command): say so
	// rather than start a second server.
	if flag.NArg() > 0 {
		hopsfind.Say(os.Stderr, "unknown command %s\n\n", hopsfind.Quoted(flag.Arg(0)))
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
			useIt := startOnData(runtime.GOOS, hopsfind.ShellQuote(old))
			// The page has no sign-in without a database here, so this line, in HOPS's log and window, is what the admin reads.
			msg := fmt.Sprintf("no HOPS database in %s (the default data folder), but there is one in %s, where HOPS 2 kept it; to use it, stop HOPS, then %s", d, old, useIt)
			slog.Error("refusing to start with a new, empty database", "error", msg)
			fmt.Fprintln(os.Stderr, msg)
			runSafeMode(&config.Config{BindHost: *host, DataDir: d}, &safemode.UnsafeStartError{
				Msg:   msg,
				Lead:  "HOPS 3 keeps its data in a \"data\" folder next to the program, and there is no database there. There is one where HOPS 2 kept it, so HOPS has not started with a new, empty one.",
				Files: []string{filepath.Join(old, "hops.db")},
				Steps: []string{"1. Stop HOPS, then " + useIt + "."},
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

	// A start-up step ahead that can take noticeable time (an upgrade, or a restore staged on Settings › Backups):
	// HOPS answers with the "HOPS is updating" page meanwhile, never a silent "can't connect" (owner, 2026-12-05).
	// Its listener is handed to HOPS's own server (openListener) or to the "can't start safely" page.
	defer stopUpdatingPage()
	if step := slowStepAhead(context.Background(), cfg.DataDir, version.String()); step != "" {
		showUpdatingPage(cfg, step)
	}

	// The start (start.go), the same in every build: a restore staged by the Backups page is applied first
	// (store.ApplyRestore), before the database is opened (never under an open connection); a failure leaves the
	// current data in place and is shown to the admin (reportRestore, below). Then hops.db, the one database, becomes a
	// new install, is upgraded from an older HOPS's data, or has its version checked.
	storeDB, upgradeOutcome, restored, started := startData(cfg)
	if !started {
		return false
	}
	defer storeDB.Close()
	// The working files a stopped backup, download or upload left in the backups folder (before the start-up backup
	// makes its own), a picture being added left in the pictures folder, and what a stopped restore's staging left in
	// the data folder. What it couldn't remove is a fact
	// of the backups: Settings › Backups and a notice say it.
	if err := store.SharedBackups(storeDB, cfg.DataDir).SweepBackupTemps(); err != nil {
		slog.Warn("startup sweep of the backups folder", "component", "backup", "error", err)
	}
	// What the start did with a staged restore: the store's notices (what couldn't be recorded is shown this run).
	unsavedRestore, journalLeft := reportRestore(storeDB, restored)
	upgradeOutcome.Notices = append(upgradeOutcome.Notices, unsavedRestore...)
	upgradeOutcome.RestoreJournalLeft = journalLeft
	if restored.applied() {
		upgradeOutcome.Reported = true // the restore's report (the check at start is a line of it)
	}

	// The settings: the one settings row of the new storage, read into memory once (store.LiveSettings). A
	// row that can't be read never becomes "every default": HOPS shows the can't-start page instead (the
	// reason is the signed-in admin's alone).
	settingsSvc, unreadable := openSettingsAtStart(cfg.DataDir, storeDB)
	if unreadable != nil {
		runSafeMode(cfg, restored.onPage(unreadable))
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

	// The admin's sign-in: the admin row and sessions of hops.db.
	authService := newSignIns(storeDB)

	// Initialize status checker, on the tables (storeDB): which tiles, their
	// interval and wait, and their results (phase 3.10). The global setting's
	// changes start a pass at once.
	statusChecker := status.NewChecker(storeDB, settingsSvc)
	statusChecker.Start()
	defer statusChecker.Stop()

	// Initialize the discovery orchestrator. Start() runs the one-time
	// startup recovery pass (the latest scan, left running by a restart →
	// failed); Stop() signals every in-flight scan to abort and waits for
	// clean exit.
	discoveryOrch := discovery.NewOrchestrator(store.ScanSink{DB: storeDB}, settingsSvc)
	discoveryOrch.Start()
	defer discoveryOrch.Stop()

	// Initialize API router
	startTime := time.Now()
	// hops.db is the router's one database. A start whose upgrade failed or was refused ended in startData, so the
	// router is given no migration of its own.
	apiRouter, router := api.NewRouter(storeDB, authService, cfg, settingsSvc, startTime, discoveryOrch)

	// Start session cleanup routine (every hour). The returned `wait`
	// blocks until the goroutine actually exits — defer it AFTER the
	// stop-channel close so an in-flight cleanup tick can finish
	// before the deferred db.Close() above runs. Started after NewRouter,
	// which sets the idle sign-out limit the cleanup reads.
	sessionCleanupStop := make(chan struct{})
	waitSessionCleanup := authService.StartCleanupRoutine(1*time.Hour, sessionCleanupStop)
	defer waitSessionCleanup()
	defer close(sessionCleanupStop)

	// The reads a viewer's page makes go through a second, read-only way into hops.db (Task 5.A7b), so they never
	// queue behind, or in front of, everything else on storeDB. Only in WAL: without it a reader would hold up saves,
	// so those reads stay on storeDB (the admin is told the folder saves slowly: SlowSavingFolder). One that can't be
	// opened makes those reads fail until the next start, the signed-in admin told to restart HOPS (api readDB).
	if upgradeOutcome.SlowSavingFolder == "" {
		reader, err := sqlitefile.OpenReader(store.LiveDBPath(cfg.DataDir))
		if err != nil {
			slog.Error("couldn't open the database for viewers' reads, so dashboards can't be shown until HOPS restarts",
				"component", "database", "error", err)
		} else {
			defer reader.Close()
		}
		apiRouter.UseReader(reader, err)
	}
	// Everything start-up has to say is recorded now, before anything can end this start (a listener that can't
	// open does): only the start-page notice, which needs the address HOPS listens on, comes later (openServing;
	// review 3.6c list r3, P1).
	apiRouter.SetUpgradeOutcome(upgradeOutcome)
	apiRouter.SetSampleAddProblem(upgradeOutcome.SampleAddProblem) // the store's add (upgradeAtStart)
	apiRouter.SetStatusHealth(statusChecker.Health)
	apiRouter.SetSyslog(syslogSender)
	apiRouter.SetLinkScanner(statusChecker)
	// About HOPS: the latest release on GitHub (asked only when the admin clicks Check now).
	apiRouter.SetVersionCheckClient(updatecheck.DefaultClient())
	defer apiRouter.Stop()

	// Configure HTTP server. Port, Listen on and the timeouts come from
	// settings — changing them in the GUI applies after a restart (the
	// server has already bound by the time a setting change would arrive).
	// --host, when given, overrides Listen on. If the saved address can't be
	// used, HOPS goes back to the last one that worked and says so.
	// The pages shown before HOPS serves itself read the same settings, the same way (startListenAddr).
	port, listen := store.ListenOf(settingsSvc.Snapshot())
	ln, err := openServing(apiRouter, cfg.DataDir, cfg.BindHost, port, listen)
	if err != nil {
		slog.Error("server failed to start", "error", err)
		fmt.Fprintln(os.Stderr, "HOPS couldn't start: "+err.Error()) // for whoever starts HOPS in a window
		os.Exit(1)
	}
	serviceListens()

	// A restart from Settings › Global settings › Restart HOPS changes no data: no start-up backup,
	// so clicking it never pushes older automatic backups out by rotation.
	fromSettings := safemode.TakeRestartMark(cfg.DataDir, time.Now())
	if fromSettings {
		if restored.applied() {
			// The waiting restore was applied by this restart (its safety backup was taken when it was staged).
			slog.Info("restarted from Settings (Restart HOPS): applied the waiting restore; no start-up backup", "component", "backup")
		} else {
			slog.Info("restarted from Settings (Restart HOPS): no start-up backup, nothing changed", "component", "backup")
		}
	}
	// The start-up backup (chooseStartBackup), made in the background and shown on Settings › Backups if it fails. Only now
	// that HOPS listens: a service whose HOPS can't is started again and again, and each start would add a copy of the same
	// data and clean an older backup away.
	backups := store.SharedBackups(storeDB, cfg.DataDir)
	if chooseStartBackup(fromSettings, backups) == startBackupMake {
		backups.MarkStartupPending()
		go makeStartBackup(backups)
	}

	addr := ln.Addr().String()
	srv := &http.Server{
		Handler:           router,
		ReadHeaderTimeout: time.Duration(settingsSvc.Int(settings.KeyHTTPReadHeaderTimeoutSeconds)) * time.Second,
		ReadTimeout:       time.Duration(settingsSvc.Int(settings.KeyHTTPReadTimeoutSeconds)) * time.Second,
		WriteTimeout:      time.Duration(settingsSvc.Int(settings.KeyHTTPWriteTimeoutSeconds)) * time.Second,
		IdleTimeout:       time.Duration(settingsSvc.Int(settings.KeyHTTPIdleTimeoutSeconds)) * time.Second,
		// The connection each request came in on, for the helper link (api.dropDeadLink).
		ConnContext: api.WithConn,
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
	stop := stopRequests()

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

// runSafeMode serves the "HOPS can't start safely" page until SIGINT/SIGTERM, on the port saved in the data, or the last one
// HOPS used when the data can't be read (startListenAddr). HOPS's own database is never opened for it, only a private copy. If
// the port can't be bound, it logs that and still waits (no restart loop).
func runSafeMode(cfg *config.Config, unsafe *safemode.UnsafeStartError) {
	ctx, cancel := stopContext()
	defer cancel()
	serveSafeMode(ctx, cfg, unsafe)
}

// serveSafeMode serves the "HOPS can't start safely" page until ctx is done, taking the "HOPS is updating" page's
// listener over when it is shown (the step it covered failed).
func serveSafeMode(ctx context.Context, cfg *config.Config, unsafe *safemode.UnsafeStartError) {
	addr, _, _ := startPageAddr(cfg) // why is in the log; the page itself is what the admin sees
	// The admin signs in against the data folder's database, through a private copy (owner, 2026-11-30,
	// "Read-only sign-in"); with none there, no one can, and the page says the log says why.
	if db := filepath.Join(cfg.DataDir, "hops.db"); unsafe.DB == "" && exists(db) {
		unsafe.DB = db
	}
	ln, err := listenTakingOver("tcp", addr)
	serviceListens() // with no address too: from here HOPS only waits to be stopped
	if err == nil {
		opts := safeModeSignIn(unsafe.DB)
		opts.Front = safeModeNames(unsafe.DB, addr)
		err = safemode.ServeListener(ctx, ln, unsafe, opts)
	}
	if err != nil {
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
		Secure:   func(r *http.Request) bool { return api.SecureBehind(r, nets) },
	}
}

// safeModeNames is the check of the name each request to the safe-mode page is for, as HOPS's own (Task 5.A5c):
// the names HOPS always knows, Other names for HOPS and the address for helpers as saved (read through a private
// copy of db). nil when they can't be read, or the data is an older release's that has no list: the page then
// answers to any name, so an admin who reaches HOPS only by a proxy's name is never shut out of recovering it.
// The page holds nothing for anyone not signed in, and its sign-in has its limit, so answering any name costs little.
func safeModeNames(db, addr string) func(http.Handler) http.Handler {
	if db == "" {
		slog.Warn("safe mode: there is no database to read Other names for HOPS from; the recovery page answers to any name", "component", "safemode")
		return nil
	}
	var names []string
	var helpers string
	newForm := false
	err := safemode.WithPrivateCopy(db, func(c *sql.DB) error {
		var n int
		if err := c.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'host_names'`).Scan(&n); err != nil || n == 0 {
			return err
		}
		newForm = true
		var err error
		if names, err = store.HostNames(context.Background(), c); err != nil {
			return err
		}
		helpers, err = store.HelpersAddress(context.Background(), c)
		return err
	})
	switch {
	case err != nil:
		slog.Warn("safe mode: couldn't read Other names for HOPS; the recovery page answers to any name", "component", "safemode", "error", err)
		return nil
	case !newForm:
		slog.Info("safe mode: the data is from a release with no Other names for HOPS; the recovery page answers to any name", "component", "safemode")
		return nil
	}
	h := api.NewHostCheck(func() []string { return names }, helpers)
	on, _, _ := net.SplitHostPort(addr)
	h.SetListening(func() string { return on }, nil)
	return h.Front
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

// openSettingsAtStart reads the one settings row at start-up. A row that can't be read never becomes "every default":
// the answer is then the can't-start page to serve instead (settingsUnreadableAtStart; the why is in HOPS's log, for
// the admin).
func openSettingsAtStart(dataDir string, storeDB *sql.DB) (*store.LiveSettings, *safemode.UnsafeStartError) {
	settingsSvc, err := store.OpenSettings(context.Background(), storeDB)
	if err == nil {
		return settingsSvc, nil
	}
	detail := ""
	var f *store.Failure
	if errors.As(err, &f) {
		detail = f.Detail()
	}
	slog.Error("couldn't read HOPS's settings at start-up", "component", "settings", "error", err, "detail", detail)
	program, _ := os.Executable() // "" when it can't be told: the steps then say "hops"
	return nil, settingsUnreadableAtStart(dataDir, program)
}

// inContainer reports whether HOPS runs in Docker (or Podman). A variable so that tests can say so.
var inContainer = func() bool { return discovery.DetectContainerIn("/") }

// settingsUnreadableAtStart is the can't-start page for a settings row HOPS couldn't read (the why is the
// signed-in admin's alone). Its steps are the one by-hand restore HOPS documents for a database that can't
// be used: a backup is a compressed file with no admin password in it, so it is unpacked with
// `hops unpack-backup`, moved in as hops.db, and given a password with `hops reset-password`. hops.db is
// kept first: it may still hold what was changed since the backup. In Docker those lines don't work, so the steps are
// Docker's (dockerSteps). program is the HOPS
// program's own path ("" when it can't be told: the steps then say "hops").
func settingsUnreadableAtStart(dataDir, program string) *safemode.UnsafeStartError {
	if program == "" {
		program = "hops"
	}
	if whole, err := filepath.Abs(dataDir); err == nil {
		dataDir = whole // the steps are typed in another folder than HOPS was started in
	}
	db, steps := filepath.Join(dataDir, "hops.db"), settingsSteps(runtime.GOOS, dataDir, program)
	if inContainer() {
		steps = dockerSteps()
	}
	return &safemode.UnsafeStartError{
		Msg:   "HOPS couldn't read its settings from its database, so it has not started",
		Lead:  "HOPS couldn't read its settings from its database, so it has not started: running on its defaults would ignore the port, the sign-in limits and everything else you set. HOPS's log says what couldn't be read.",
		Files: []string{db},
		Steps: steps,
	}
}

// dockerSteps are the steps for a HOPS in Docker: Docker's own line to restart it (DEPLOY-DETAILS.md › Running as a system service ›
// With Docker), and where DEPLOY-DETAILS.md has the steps to put a backup back (Put a backup back by hand), which are typed
// outside HOPS's container.
func dockerSteps() []string {
	return []string{
		"1. " + restartInDocker + ". A database that was busy for a moment reads fine at the next start.",
		"2. If this page comes back, put back a backup by hand. The steps are " + store.BackByHandUnder,
	}
}

// restartInDocker is howByHand's restart for a HOPS in Docker.
const restartInDocker = "Restart HOPS: " + whereDockersLinesAre + ", type docker compose restart"

// whereDockersLinesAre is where a docker compose line finds HOPS.
const whereDockersLinesAre = "in a terminal on the computer Docker runs on, in the folder with HOPS's docker-compose.yml"

func settingsSteps(goos, dataDir, program string) []string {
	how := howByHand(goos)
	data := hopsfind.ShellQuote(dataDir) // for the line of reset-password, which would look for a HOPS by itself without it
	refused := ""
	installed := func(on selfinstall.System) bool {
		l := selfinstall.Layout{On: on}
		return program == l.Program() && dataDir == l.Data()
	}
	switch goos {
	case "windows":
		program, data = selfinstall.Windows.Typed(program), selfinstall.Windows.Word(dataDir)
	case "linux":
		if installed(selfinstall.Linux) {
			return installedLinuxSteps()
		}
		program = hopsfind.ShellQuote(program)
		refused = " If a line is refused for lack of rights, type sudo and a space before it." // it depends on whose folder it is
	case "darwin":
		if installed(selfinstall.Mac) {
			return installedMacSteps(how)
		}
		program = hopsfind.ShellQuote(program)
	}
	db, backups := filepath.Join(dataDir, "hops.db"), filepath.Join(dataDir, "backups")
	return []string{
		"1. " + how.restart + ". A database that was busy for a moment reads fine at the next start.",
		"2. If this page comes back, put back a backup by hand. First stop HOPS" + how.thenStop + ", and copy " + db + " somewhere safe: it may still hold what you changed since the backup.",
		"3. On the computer that runs HOPS, " + how.terminal + " and unpack the newest backup, the newest file ending in .db.gz in " + backups + ": run " + program + " " + unpackBackupCommand + " followed by that file's full name, in quotes. It writes a file beside it with the same name, starting unpacked- and ending in .db, and changes nothing else." + refused,
		"4. In " + dataDir + ", move hops.db somewhere else, with hops.db-wal and hops.db-shm if they are there. Then move the unpacked file into " + dataDir + " and rename it hops.db.",
		"5. A backup holds no admin password. In the same terminal, run " + program + " " + resetPasswordCommand + " --data " + data + " and note the temporary password it prints.",
		"6. Start HOPS" + how.thenStart + " and sign in with it. HOPS asks you to choose a new password.",
	}
}

// installedMacSteps are the same steps for the HOPS that the install command put on a Mac. The lines that stop and start HOPS
// are those of DEPLOY-DETAILS.md › Running as a system service › Mac, and the ones that move the old data aside those of
// DEPLOY-DETAILS.md › Put a backup back by hand. The others are only here: that part of the guide restores the backup in a
// new HOPS, with clicks. Its data folder opens only with sudo, and what is put in it has to be given to the account HOPS runs as.
func installedMacSteps(how byHand) []string {
	return installedSteps(installedLines{
		restart: how.restart,
		stop:    "in the same Terminal, type " + macStopLine + ". Then go to HOPS's folder: type cd \"/Library/Application Support/HOPS\"",
		list:    "sudo ls -ltr data/backups",
		unpack:  "sudo ./hops " + unpackBackupCommand + " data/backups/<backup_name>.db.gz",
		keep:    "sudo mkdir -m 700 data.before && sudo sh -c 'mv data/hops.db* data.before/'",
		before:  "data.before",
		put:     "sudo mv data/backups/unpacked-<backup_name>.db data/hops.db, then sudo chown _hops:_hops data/hops.db",
		reset:   "sudo ./hops " + resetPasswordCommand + " --data \"/Library/Application Support/HOPS/data\"",
		start:   macStartLine,
	})
}

// installedLinuxSteps are the same steps for the HOPS that the install command or the Proxmox script put on Linux. Which
// lines the guide has too is as for a Mac (installedMacSteps; there with sudo). Its data folder opens only with full rights,
// and a container may have no sudo, so the reader gets those rights first, in either way.
func installedLinuxSteps() []string {
	const stop, start = "systemctl stop hops", "systemctl start hops"
	return installedSteps(installedLines{
		restart: "Restart HOPS. First get a terminal with full rights: on a Linux computer or virtual machine, open a terminal and type sudo -i; " +
			"for a Proxmox container, open the Proxmox server's Shell and type pct enter <container_number>, with the container's number, such as 105, " +
			"in place of <container_number>. Then type " + stop + ", then " + start,
		stop:   "in the same terminal, type " + stop,
		list:   "ls -ltr /var/lib/hops/backups",
		unpack: "runuser -u hops -- /opt/hops/hops " + unpackBackupCommand + " /var/lib/hops/backups/<backup_name>.db.gz",
		keep:   "mkdir -m 700 /var/lib/hops-before && mv /var/lib/hops/hops.db* /var/lib/hops-before/",
		before: "hops-before",
		put:    "mv /var/lib/hops/backups/unpacked-<backup_name>.db /var/lib/hops/hops.db",
		reset:  "/opt/hops/hops " + resetPasswordCommand + " --data /var/lib/hops",
		start:  start,
	})
}

// installedLines are the lines to type in installedSteps. restart is a whole sentence, and stop says where to type too. before is
// the name of the folder that keep makes; keep is 1 line that moves nothing when that folder is there already.
type installedLines struct{ restart, stop, list, unpack, keep, before, put, reset, start string }

// installedSteps are the steps of settingsSteps for a HOPS in the standard places, where each has a line to type.
func installedSteps(l installedLines) []string {
	return []string{
		"1. " + l.restart + ". A database that was busy for a moment reads fine at the next start.",
		"2. If this page comes back, put back a backup by hand. First stop HOPS: " + l.stop + ".",
		"3. Type " + l.list + " to see your backups, the newest at the bottom. Unpack the newest one that ends in .db.gz: type " + l.unpack + ", with its name, without .db.gz, in place of <backup_name>. It writes a file beside it with the same name, starting unpacked- and ending in .db, and changes nothing else.",
		"4. Keep the data HOPS can't read, as it may still hold what you changed since the backup. If the next line says that the folder is there already, you have done this before, and it moved nothing: type it again with another name in place of " + l.before + ", each time. Type " + l.keep + ". Then put the unpacked backup in its place, with the same name in place of <backup_name>: type " + l.put + ".",
		"5. A backup holds no admin password. Type " + l.reset + " and note the temporary password it prints.",
		"6. Start HOPS: type " + l.start + ". Then open HOPS and sign in with the temporary password. HOPS asks you to choose a new password.",
	}
}

// newSignIns is the admin's sign-in, on storeDB (hops.db): its admin row and sessions table.
func newSignIns(storeDB *sql.DB) *store.SignIns { return store.NewSignIns(storeDB) }

// startBackup is the backup a start makes (chooseStartBackup).
type startBackup int

const (
	startBackupNone    startBackup = iota // a restart from Settings › Global settings › Restart HOPS
	startBackupUpgrade                    // the safety backup before the upgrade, made at this start, is its backup
	startBackupMake                       // a start-up backup
)

// chooseStartBackup is the backup this start makes. A restart from Settings › Global settings › Restart HOPS changes
// no data: no start-up backup, so clicking it never pushes older automatic backups out by rotation. The safety backup
// before an upgrade made at this start is this start's backup: one upgrade makes one. Any other start makes a
// start-up backup (makeStartBackup). Each is logged.
func chooseStartBackup(fromSettings bool, backups *store.BackupService) startBackup {
	switch {
	case fromSettings:
		return startBackupNone // logged with the restart's own line
	case backups.MadeSinceStart(store.BackupBeforeUpgrade):
		slog.Info("the safety backup before the upgrade is this start's backup", "component", "backup")
		return startBackupUpgrade
	}
	return startBackupMake
}

// makeStartBackup makes the start-up backup. One that fails is a fact of the backups (Settings › Backups says it) and
// is logged.
func makeStartBackup(backups *store.BackupService) {
	made, err := backups.Make(context.Background(), store.BackupStartup, "")
	if err != nil {
		slog.Warn("failed to create startup backup", "component", "backup", "error", err)
		return
	}
	slog.Info("startup backup created", "component", "backup", "name", made.Backup.FileName)
}
