package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/helperbundle"
	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
	"github.com/weaversgrainthorpe/HOPS/internal/iconsets"
	"github.com/weaversgrainthorpe/HOPS/internal/packedfs"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/updatecheck"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
	"github.com/weaversgrainthorpe/HOPS/internal/web"
)

// spaFS is the embedded SvelteKit SPA, rooted so request "/" maps to
// "index.html" and "/_app/..." to "_app/...". Its text files are stored
// gzip-compressed (frontend/scripts/pack-gzip.mjs runs after vite build) and
// packedfs reads and serves them. fs.Sub can only fail if the embedded
// "build" directory is absent, which embed guarantees at compile time — so a
// failure here is a build-time bug, not a runtime condition.
var spaFS = func() *packedfs.FS {
	sub, err := fs.Sub(web.BuildFS, "build")
	if err != nil {
		panic(fmt.Sprintf("embedded frontend missing build/: %v", err))
	}
	return packedfs.New(sub)
}()

// Router holds all dependencies for the API
type Router struct {
	// bgMu serialises every load-change-save of backgrounds.json (pictures and their categories), so
	// two saves at once never silently drop one of them. Lock order (one for all of HOPS): bgMu, then
	// iconFilesMu, then a database transaction; never take bgMu or iconFilesMu while holding a
	// transaction (the pool has one connection).
	bgMu sync.Mutex
	// iconCatMu serialises adding an icon category, so its count against the
	// 200 cap and its insert are one step (Task 113, F8).
	iconCatMu sync.Mutex
	db        *sql.DB
	// storeDB: once start-up converted the data (data rework phase 3.1), the new tables dashboards are read
	// from (tables_read.go); nil until SetStore. upgrade: what that start-up's upgrade left to say.
	storeDB *sql.DB
	backups *store.BackupService // Settings › Backups on the backups table (backups_tables.go); nil until SetStore
	// reportedCheckAt is when the check at start that this start's report says ended (zero: none reported); its
	// result is the report's, not the notices' (reportOrWaitStartCheck).
	reportedCheckAt time.Time
	upgrade         UpgradeOutcome
	upgradeUnsaved  []notice                  // start-up notices the store couldn't record, shown this run (SetUpgradeOutcome)
	migration       configdoc.MigrationResult // startup v2→v3 outcome; a failure makes config endpoints return 503
	authService     *auth.Service
	config          *config.Config
	settings        *store.LiveSettings
	mux             *http.ServeMux
	routes          []string // every registered pattern, recorded by handle()
	rateLimiter     *RateLimiter
	lookupLimiter   *RateLimiter  // POST /api/lookup per client (lookup_handlers.go)
	lookupSlots     chan struct{} // POST /api/lookup: at most this many at once
	// fileUploadSlot: one file upload read at a time (each holds up to 5 MiB
	// of text, twice, while its addresses are picked out).
	fileUploadSlot chan struct{}
	backupManager  *database.BackupManager
	startTime      time.Time
	bootID         string // random per start (GET /api/health): tells a restart from a long uptime
	discoveryStore *discovery.Store
	discoveryOrch  *discovery.Orchestrator
	// shutdownReq is closed by handlers that want to trigger a graceful
	// server restart (most notably backup-restore — restoring a SQLite
	// file under an open connection leaves the running process with a
	// stale view). main.go selects on it alongside SIGTERM.
	shutdownReq      chan struct{}
	appCSP           string          // CSP for app pages and API responses, with the SPA's inline-script hashes (csp.go)
	mu               sync.RWMutex    // guards trustedProxies (rebuilt on settings change requires restart, but the slice itself is accessed concurrently)
	trustedProxies   []*net.IPNet    // parsed at construction from settings.proxy.trusted_cidrs
	trustedListBad   bool            // a saved trusted proxy address couldn't be read: it isn't trusted (trustedListNotice)
	notices          noticeState     // dismissed one-time notices (notices.go)
	sampleErr        error           // why the built-in Sample fails the save checks, or nil (sample_check.go)
	iconSetsBad      iconSetProblems // which built-in icon sets couldn't be read, at start or since (icon_sets_check.go)
	sampleAddProblem string          // why the one-time add of the 3.2 sample failed at start, or "" (sample_check.go)
	outsideProblem   string          // why the one-time copy of outside pictures couldn't finish at start, or "" (outside_pass.go)
	outsideHeld      bool            // the one-time copy waited: this start's upgrade backup failed (Task 199 review 1, I1)
	picNotes         pictureNotes    // the pass's leftover notices (outside_pictures_api.go)
	bgRenameErr      error           // why the Uploaded → Uploads background category rename failed, or nil (backgrounds_rename.go)
	// cleanupWaitUnread: HOPS couldn't read whether an upgrade's wait before the first backup clean-up applies (the
	// reason is in HOPS's log): it waits a day to be safe, and says so (backups_tables.go startBackups).
	cleanupWaitUnread bool
	cleanupStop       chan struct{} // stops the daily backup cleanup
	sizeNotes         sizeNoteState // tiles whose unknown size became Medium (notices.go)
	grownNotes        sizeNoteState // folders the move to 3.2 made bigger (notices.go, ruling E)
	keyNotes          sizeNoteState // tiles whose stored address holds a password or key (stored_keys_notice.go)
	// storedKeysProblem: the one-time stored-keys check couldn't run (a warning notice; it runs again).
	storedKeysProblem string
	v2Notes           v2NoteState          // HOPS 2 settings the upgrade did not carry over (v2_globals.go)
	iconLeftovers     leftoverState        // deleted icon files that couldn't be removed (icons_manage.go)
	iconFilesMu       sync.Mutex           // an icon file and its icons row are written together under it (icons_adopt.go)
	iconAdopt         adoptState           // icon files that couldn't be added to the library (icons_adopt.go)
	statusHealth      func() status.Health // the status checker's own state (status_notices.go); nil until SetStatusHealth
	syslog            syslogSender         // the syslog sender (syslog.go); nil until SetSyslog
	csrfKeyMu         sync.Mutex           // guards csrfKey
	csrfKey           []byte               // the HMAC key binding CSRF tokens to sessions, loaded once (csrf.go)
	helperStore       *helpers.Store       // computers paired with the HOPS helper (helpers_link.go)
	helperReg         *helpers.Registry    // their live links
	helperSeen        unsavedSeen          // "last seen" moments that couldn't be saved (helpers_link.go)
	helperRuns        *helpers.Runs        // SSH script runs, by tile, in memory (script_runs.go)
	helperBundle      *helperbundle.Bundle // the HOPS helper downloads built into this binary (helper_install.go)
	helperKeyMu       sync.Mutex           // guards helperKey
	helperKey         []byte               // the HMAC key signing update keys, loaded once (helper_install.go)
	runLimiter        *RateLimiter         // new script runs per client (script_runs.go)
	tileCheckLimiter  *RateLimiter         // GET /api/runs/tile per client (script_runs.go)
	statusLimiter     *RateLimiter         // GET /api/status?id=… per client (handlers.go)
	pairLimiter       *RateLimiter         // helper pairing attempts per client (helpers_link.go)
	reportLimiter     *RateLimiter         // helper reports per helper id (helpers_link.go)
	reportRefusals    *reportRefusals      // logs the reports reportLimiter refused
	scriptLimiter     *RateLimiter         // install-script fetches per client (helper_install.go)
	downloadLimiter   *RateLimiter         // helper downloads per client (helper_install.go)
	versionLimiter    *RateLimiter         // GET /api/version/latest per client (version_latest.go)
	versionCheck      *updatecheck.Checker // asks GitHub for the latest HOPS (version_latest.go)
	streamsClosing    chan struct{}        // closed by CloseStreams: helper links and run event streams end
	closeStreamsOnce  sync.Once
	streamsMu         sync.Mutex
	streamsPerClient  map[string]int    // run event streams open per client (script_runs.go)
	linkScanMu        sync.Mutex        // guards linkScanner and linkScan
	linkScanner       LinkScanner       // the status checker's one-off scan (dead_links_scan.go); nil until SetLinkScanner
	linkScan          *linkScan         // the latest "Check all links now" scan, or nil
	linkScanPrev      *linkScan         // the scan the latest one replaced, kept so its page can read why it stopped
	leases            *editLeases       // dashboards open in an edit session, in memory only (edit_lease.go)
	servingMu         sync.RWMutex      // guards inUse and serving
	inUse             map[string]string // restart settings as read at start (server_state.go)
	trustedInUse      []string          // the trusted proxy addresses as read at start
	serving           Serving           // the address HOPS listens on (server_state.go)

	// The reports whose file couldn't be written at this start (their notices say so), and those written whose name
	// couldn't be kept with them (reports.go; set only at start, before HOPS serves).
	reportUnwritten  map[int64]error
	reportNameUnkept map[int64]string
}

// CloseStreams ends every long-lived response (helper links, run event
// streams) at once, so a graceful shutdown doesn't wait for them. main.go
// registers it with http.Server.RegisterOnShutdown. Idempotent.
func (r *Router) CloseStreams() {
	r.closeStreamsOnce.Do(func() { close(r.streamsClosing) })
}

// RequestShutdown is the API-side handle for the shutdown channel.
// Idempotent — calling it twice is harmless. Used after operations
// that leave the running process with a stale DB connection.
func (r *Router) RequestShutdown() {
	r.mu.Lock()
	defer r.mu.Unlock()
	select {
	case <-r.shutdownReq:
		// already closed
	default:
		close(r.shutdownReq)
	}
}

// ShutdownRequested returns the channel main.go selects on.
func (r *Router) ShutdownRequested() <-chan struct{} { return r.shutdownReq }

// Stop tears down router-owned background goroutines. Currently just
// the rate-limiter's cleanup loop; future singletons live here too.
// Defer-friendly: callers wire `defer router.Stop()` in main alongside
// the other component teardowns.
func (r *Router) Stop() {
	if r.rateLimiter != nil {
		r.rateLimiter.Stop()
	}
	if r.lookupLimiter != nil {
		r.lookupLimiter.Stop()
	}
	if r.runLimiter != nil {
		r.runLimiter.Stop()
	}
	if r.tileCheckLimiter != nil {
		r.tileCheckLimiter.Stop()
	}
	if r.statusLimiter != nil {
		r.statusLimiter.Stop()
	}
	if r.downloadLimiter != nil {
		r.downloadLimiter.Stop()
	}
	if r.pairLimiter != nil {
		r.pairLimiter.Stop()
	}
	if r.reportLimiter != nil {
		r.reportLimiter.Stop()
	}
	if r.scriptLimiter != nil {
		r.scriptLimiter.Stop()
	}
	if r.versionLimiter != nil {
		r.versionLimiter.Stop()
	}
	if r.versionCheck != nil {
		r.versionCheck.Stop() // a GitHub check under way ends before the database closes
	}
	if r.cleanupStop != nil {
		close(r.cleanupStop)
		r.cleanupStop = nil
	}
	if r.backupManager != nil {
		r.backupManager.StopChecks() // a running database check ends before the database closes
	}
	if c := r.dbChecks(); c != nil {
		c.Stop() // the new tables' check too (phase 3.6d)
	}
	r.stopLinkScan()
}

// dailyBackupCleanup applies the retention rules every interval until Stop.
func (r *Router) dailyBackupCleanup(interval time.Duration, stop <-chan struct{}) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			r.backupCleanupOnce()
		case <-stop:
			return
		}
	}
}

// backupCleanupOnce is one round of the daily clean-up.
func (r *Router) backupCleanupOnce() {
	if r.backups != nil {
		// The backups of the tables: the clean-up, then the pictures nothing needs any more. What either
		// couldn't do is kept as a fact and shown on Settings › Backups (never only logged). The old
		// manager's clean-up never runs beside it: both work in the one backups folder, and the old one
		// knows no pin of the tables, so it would delete files the tables still list.
		_, _ = r.backups.Rotate(context.Background()) // what it couldn't do is a fact, and logged once there (noteRotation)
		r.backups.Sweep(context.Background())
	} else if err := r.backupManager.CleanupOldBackups(); err != nil {
		slog.Warn("daily backup cleanup could not delete everything", "component", "backup", "error", err)
	}
}

// RateLimiter provides simple rate limiting for login attempts
type RateLimiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
	limit    int
	window   time.Duration
	stopCh   chan struct{}
}

// NewRateLimiter creates a rate limiter with periodic cleanup of stale entries
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	rl := &RateLimiter{
		attempts: make(map[string][]time.Time),
		limit:    limit,
		window:   window,
		stopCh:   make(chan struct{}),
	}
	go rl.cleanupLoop()
	return rl
}

// cleanupLoop periodically removes stale IP entries to prevent unbounded memory growth
func (rl *RateLimiter) cleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			rl.cleanup()
		case <-rl.stopCh:
			return
		}
	}
}

// cleanup removes IPs with no recent attempts
func (rl *RateLimiter) cleanup() {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	windowStart := now.Add(-rl.window)
	for ip, times := range rl.attempts {
		var recent []time.Time
		for _, t := range times {
			if t.After(windowStart) {
				recent = append(recent, t)
			}
		}
		if len(recent) == 0 {
			delete(rl.attempts, ip)
		} else {
			rl.attempts[ip] = recent
		}
	}
}

// Stop shuts down the cleanup goroutine
func (rl *RateLimiter) Stop() {
	close(rl.stopCh)
}

// SetLimit updates the per-IP attempt limit at runtime. Existing recorded
// attempts are unaffected; the new limit applies on the next Allow call.
func (rl *RateLimiter) SetLimit(limit int) {
	if limit <= 0 {
		return
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()
	rl.limit = limit
}

// Allow checks if a request from the given IP should be allowed
func (rl *RateLimiter) Allow(ip string) bool {
	ip = clientBucket(ip)
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	windowStart := now.Add(-rl.window)

	// Filter out old attempts
	var recent []time.Time
	for _, t := range rl.attempts[ip] {
		if t.After(windowStart) {
			recent = append(recent, t)
		}
	}

	if len(recent) >= rl.limit {
		rl.attempts[ip] = recent
		return false
	}

	rl.attempts[ip] = append(recent, now)
	return true
}

// Refund takes back the newest attempt recorded for ip (the sign-in limit
// counts only failed sign-ins: Allow reserves a place before the password is
// checked, so parallel guesses can't all slip past the limit, and a sign-in
// that succeeds gives its place back).
func (rl *RateLimiter) Refund(ip string) {
	ip = clientBucket(ip)
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if n := len(rl.attempts[ip]); n > 0 {
		rl.attempts[ip] = rl.attempts[ip][:n-1]
	}
}

// NewRouter creates a new API router with all routes configured. All
// admin-tunable knobs (login rate limit, trusted proxies, etc.) come from
// the settings service, not the static config — those are now configurable
// via the GUI in /api/settings.
func NewRouter(db *sql.DB, authService *auth.Service, cfg *config.Config, settingsSvc *store.LiveSettings, startTime time.Time, discoveryStore *discovery.Store, discoveryOrch *discovery.Orchestrator, migration configdoc.MigrationResult) (*Router, http.Handler) {
	// Login rate limit comes from settings (default 20/min, validated by the
	// settings service so it's always sane here).
	rateLimit := settingsSvc.Int(settings.KeyAuthLoginRateLimitPerMin)
	if rateLimit <= 0 {
		rateLimit = 20
	}

	// The trusted proxy list, as it was at this start (a change applies after a restart).
	trustedList := settingsSvc.TrustedProxies()

	// The backup manager is shared with main.go (startup backup, restore at
	// start), so the failures it records reach the UI.
	// It is on the database the old code opens (cfg.DBPath): one manager, the same one main.go uses.
	backupManager := database.SharedBackupManager(cfg.DBPath())
	backupManager.SetRetention(func() database.RetentionPolicy {
		count, unusable := settingsSvc.Int(settings.KeyBackupCount), settingUnusable(settingsSvc, settings.KeyBackupCount)
		return database.RetentionPolicy{Count: count, Unusable: unusableWordsIf(unusable, count)}
	})
	if LookOnly(cfg) {
		// The look-only preview deletes no backup (lookonly_dev.go): its clean-ups wait for good.
		backupManager.SetCleanupWait(time.Now().AddDate(100, 0, 0))
	} else {
		// A normal start: the settings are read, so start-up's hold on the automatic clean-ups
		// (cmd/hops openBackupManager) is released. Nothing waits on a new install.
		backupManager.SetCleanupWait(time.Time{})
	}

	// The attic sweep reads what the running app references.
	backupManager.SetLiveDB(db)
	// A change to Number of backups kept counts the backups again at once, so
	// the over-the-number notice appears or goes with it (Task 169, U1).
	settingsSvc.Subscribe(settings.KeyBackupCount, func() { backupManager.NoteOverNumber() })

	r := &Router{
		db:               db,
		migration:        migration,
		authService:      authService,
		config:           cfg,
		settings:         settingsSvc,
		mux:              http.NewServeMux(),
		rateLimiter:      NewRateLimiter(rateLimit, time.Minute),
		lookupLimiter:    NewRateLimiter(lookupPerMinute, time.Minute),
		lookupSlots:      make(chan struct{}, lookupAtOnce),
		fileUploadSlot:   make(chan struct{}, 1),
		backupManager:    backupManager,
		startTime:        startTime,
		bootID:           newBootID(),
		discoveryStore:   discoveryStore,
		discoveryOrch:    discoveryOrch,
		shutdownReq:      make(chan struct{}),
		cleanupStop:      make(chan struct{}),
		trustedProxies:   parseTrustedProxyCIDRs(trustedList),
		trustedInUse:     trustedList,
		trustedListBad:   len(parseTrustedProxyCIDRs(trustedList)) != len(trustedList), // an entry HOPS didn't write: said (trustedListNotice)
		runLimiter:       NewRateLimiter(runsPerMinute, time.Minute),
		tileCheckLimiter: NewRateLimiter(tileChecksPerMinute, time.Minute),
		statusLimiter:    NewRateLimiter(statusBatchesPerMinute, time.Minute),
		pairLimiter:      NewRateLimiter(pairPerMinute, time.Minute),
		reportLimiter:    NewRateLimiter(helperReportsPerMinute, time.Minute),
		reportRefusals:   newReportRefusals(),
		scriptLimiter:    NewRateLimiter(installScriptsPerMinute, time.Minute),
		downloadLimiter:  NewRateLimiter(helperDownloadsPerMinute, time.Minute),
		versionLimiter:   NewRateLimiter(versionLatestPerMinute, time.Minute),
		streamsClosing:   make(chan struct{}),
		streamsPerClient: map[string]int{},
		leases:           newEditLeases(),
	}
	// No HTTP client until main.go sets one (SetVersionCheckClient): a test router never reaches GitHub.
	r.versionCheck = updatecheck.New(version.String(), db)
	r.helperStore = helpers.NewStore(db)
	r.helperReg = helpers.NewRegistry()
	r.helperRuns = helpers.NewRuns(r.helperStore, r.helperReg)
	r.devMintHelperCode() // -tags dev only (--test-helper-code-file); nothing in a release build
	r.helperBundle = helperbundle.Current(version.String())
	switch r.helperBundle.State {
	case helperbundle.Absent:
		slog.Info("this HOPS was built without the HOPS helper downloads", "component", "helpers")
	case helperbundle.Broken:
		// Settings › HOPS helpers says so too (GET /api/helpers/install-info).
		slog.Error("the HOPS helper downloads can't be served", "component", "helpers", "problem", r.helperBundle.Problem)
	}

	// Optional idle sign-out, read on every validation so a change applies at once.
	authService.SetIdleLimit(func() time.Duration {
		return time.Duration(settingsSvc.Int(settings.KeyAuthSessionIdleHours)) * time.Hour
	})

	// Live-update the rate limit when the admin changes it via Settings.
	settingsSvc.Subscribe(settings.KeyAuthLoginRateLimitPerMin, func() {
		if n := settingsSvc.Int(settings.KeyAuthLoginRateLimitPerMin); n > 0 {
			r.rateLimiter.SetLimit(n)
		}
	})

	// The old code's dismissed notices and armed lists: not on the new tables' path (notices_tables.go, phase 3.6c),
	// whose notices are the store's and whose upgrade lists every change itself.
	oldNotices := !tablesHoldData(cfg)
	if oldNotices {
		r.notices.load(db) // a failure is logged and retried on GET /api/config
	}
	r.checkSample()                 // a bad built-in Sample is a sticky notice (sample_check.go)
	r.checkIconSets(iconsets.Check) // a damaged built-in icon set is a sticky notice (icon_sets_check.go)
	r.checkIconSetCategories(iconsets.CheckCategories)
	// The old code's passes over its own icons folder and backgrounds list: not while the new tables hold the data
	// (the upgrade removed those files, and the pictures are the store's: review S10).
	if oldNotices {
		// 3.2: the background category "Uploaded" becomes "Uploads"; a failure is a notice (backgrounds_rename.go).
		if err := r.renameUploadedBackgroundCategory(); err != nil {
			slog.Error("could not rename the Uploaded background category", "component", "backgrounds", "error", err)
			r.bgRenameErr = err
		}
		r.sweepIconLeftovers() // interrupted icon deletes; failures become an admin notice
		r.adoptOrphanIcons()   // icon files without a library row (3.1 and earlier, restores); failures become an admin notice
	}
	// Task 195: when old data has arrived (an upgrade, a restore), each picture at an outside address is
	// copied in once or removed, before HOPS serves a page (bounded: outsideBgBudget, outsideIconBudget);
	// never again by itself. What was removed is listed, and the admin's notice links to the list.
	// Not in the look-only preview (dev builds, lookonly_dev.go): the store's upgrade made the one try (tenet 10).
	if !migration.Failed && !LookOnly(cfg) {
		r.outsidePicturesAtStart()
		r.storedKeysOnce() // Task 166: addresses older imports brought in with a password or key: one notice
	}
	if len(migration.SizeChanges) > 0 && oldNotices {
		// Name each tile's dashboard from the migrated document; if it cannot
		// be read the dashboard id stands in (the notice is never dropped).
		doc, err := configdoc.Load(db)
		if err != nil {
			slog.Error("notices: cannot read config to name normalised tiles' dashboards", "component", "api", "error", err)
		}
		r.sizeNotes.add(sizeNoteItems(migration.SizeChanges, doc)...)
		r.armList(&r.sizeNotes) // kept until dismissed, across restarts
	}
	r.v2Notes.set(v2GlobalLines(migration.V2Globals, v2FromUpgrade()))
	// Folders the move to 3.2 made bigger (room for the folders inside them to open): said, never log-only.
	r.grownNotes.prefix = noticeFoldersGrownPrefix
	r.grownNotes.lead = grownLead
	if len(migration.LayoutUpgrade.FoldersGrown) > 0 && oldNotices {
		doc, err := configdoc.Load(db)
		if err != nil {
			slog.Error("notices: cannot read config to name the folders made bigger", "component", "api", "error", err)
		}
		r.grownNotes.add(grownNoteItems(migration.LayoutUpgrade.FoldersGrown, doc)...)
		r.armList(&r.grownNotes) // kept until dismissed, across restarts
	}

	// Task 169: the database check at every start (the file, the links, HOPS's
	// own data), after the start-up passes above and before serving: it waits
	// up to startCheckWait, then carries on while HOPS serves (db_check.go).
	backupManager.SetDataChecker(r.checkStoredData)
	backupManager.SetOutsideChecker(r.checkOutsideForDatabase) // Check database's outside pictures (Task 195)
	if !tablesHoldData(cfg) {
		r.startDatabaseCheck() // on the new tables, the check at start is the store's (SetUpgradeOutcome; phase 3.6d)
	}

	// Retention also runs once a day, so a lowered number takes effect even
	// when no new backup is taken. A failure is recorded as a notice.
	go r.dailyBackupCleanup(24*time.Hour, r.cleanupStop)

	r.snapshotInUse()
	r.setupRoutes()
	r.appCSP = appContentSecurityPolicy(r.spaIndexHTML())
	return r, r.securityHeadersMiddleware(r.corsMiddleware(r.recoverMiddleware(r.loggingMiddleware(gzipMiddleware(r.gate(r.mux))))))
}

// parseTrustedProxyCIDRs converts validated CIDR strings into IPNets. The
// settings service has already rejected malformed entries via its validator,
// so ParseCIDR is not expected to fail here.
// ParseTrustedProxies is parseTrustedProxyCIDRs, for the safe-mode page's sign-in (main.go).
func ParseTrustedProxies(cidrs []string) []*net.IPNet { return parseTrustedProxyCIDRs(cidrs) }

func parseTrustedProxyCIDRs(cidrs []string) []*net.IPNet {
	var out []*net.IPNet
	for _, cidr := range cidrs {
		if _, network, err := net.ParseCIDR(cidr); err == nil {
			out = append(out, network)
		}
	}
	return out
}

// protected wraps a handler with auth + CSRF middleware. Use this for any
// route that requires an authenticated session and accepts state-changing
// HTTP methods. CSRF middleware safely skips GET/HEAD/OPTIONS so it's safe
// to use on read-only handlers too.
func (r *Router) protected(h http.HandlerFunc) http.HandlerFunc {
	return r.authMiddleware(r.csrfMiddleware(func(w http.ResponseWriter, req *http.Request) {
		// After the sign-in and CSRF checks, never before: HOPS backs its data up before each change to the
		// tables (tenet 9), and what that backup couldn't do rides to the change's answer (backups_tables.go).
		req, done := r.withBackupBefore(req)
		if done == nil {
			h(w, req)
			return
		}
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		h(sw, req)
		done(context.WithoutCancel(req.Context()), sw.status)
	}))
}

// publicRead serves a route whose GET is public and whose writes are admin-only.
// The split happens here, at registration, so every write goes through the
// standard protected wrapper (auth + CSRF) and no handler gates a method
// inline. Methods in neither get nor writes answer 405.
func (r *Router) publicRead(get http.HandlerFunc, writes map[string]http.HandlerFunc) http.HandlerFunc {
	guarded := make(map[string]http.HandlerFunc, len(writes))
	for m, h := range writes {
		guarded[m] = r.protected(h)
	}
	return func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodGet {
			get(w, req)
			return
		}
		if h, ok := guarded[req.Method]; ok {
			h(w, req)
			return
		}
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// adminRead is publicRead with the GET admin-only too: every method goes through the standard
// protected wrapper (auth, and CSRF for writes). Methods in neither answer 405 (after the session check).
func (r *Router) adminRead(get http.HandlerFunc, writes map[string]http.HandlerFunc) http.HandlerFunc {
	return r.protected(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodGet {
			get(w, req)
			return
		}
		if h, ok := writes[req.Method]; ok {
			h(w, req)
			return
		}
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	})
}

// handle registers a route on the mux and records its pattern, so the route
// audit test (route_audit_test.go) can enumerate every registration and demand
// that each one is classified. All routes MUST be registered through this
// method, never r.mux directly (a test enforces that).
func (r *Router) handle(pattern string, h http.HandlerFunc) {
	r.routes = append(r.routes, pattern)
	if _, own := ownBodyCap[pattern]; !own {
		h = capBody(defaultBodyCap, h)
	}
	r.mux.HandleFunc(pattern, h)
}

// setupRoutes configures all API routes
func (r *Router) setupRoutes() {
	// Public API routes
	r.handle("/api/health", r.handleGetHealth)
	r.handle("/api/version", r.handleGetVersion)
	// The latest HOPS on GitHub (version_latest.go): GET is public and read-only from
	// memory; POST is an admin's Check now, at most once a minute.
	r.handle("/api/version/latest", r.publicRead(r.handleVersionLatest, map[string]http.HandlerFunc{
		http.MethodPost: r.handleVersionCheckNow,
	}))
	r.handle("/api/config", r.handleConfig)
	r.handle("/api/config/dashboard/", r.handleConfigDashboard)
	r.handle("/api/dashboards", r.protected(r.handleDashboardsRoot))
	r.handle("/api/dashboards/", r.protected(r.handleDashboards))
	// Intentionally public — the SPA polls this for tile colour indicators
	// before login so a viewer landing on a public dashboard sees status
	// dots immediately. Entry IDs are random UUIDs from the user's own
	// config, so this is not a data-leak surface; an Admin only dashboard's
	// tiles answer a viewer as unknown ids (admin_only.go). Don't "tighten" it
	// without re-reading the dashboard-render path.
	r.handle("/api/status/", r.handleGetStatus)
	// The same answers for many tiles in one request (the page's poll): the
	// config is read once for all of them. Public for the same reason.
	r.handle("/api/status", r.handleGetStatusBatch)
	r.handle("/api/auth/login", r.handleLogin)
	r.handle("/api/auth/check", r.handleAuthCheck)

	// Protected API routes (require authentication + CSRF token for mutations)
	r.handle("/api/auth/logout", r.protected(r.handleLogout))
	r.handle("/api/auth/change-password", r.protected(r.handleChangePassword))
	r.handle("/api/config/export", r.protected(r.handleExportConfig))
	r.handle("/api/config/import", r.protected(r.handleImportConfig))
	r.handle("/api/config/reset", r.protected(r.handleResetConfig))
	r.handle("/api/notices/", r.protected(r.handleNotices))

	// Backup management routes. Note the asymmetry, kept deliberately:
	//   POST /api/backups            → create a new backup
	//   POST /api/backups/{name}     → RESTORE the named backup
	//   GET  /api/backups/{name}     → download it
	//   GET/POST /api/backups/cleanup, POST /api/backups/upload are
	//   sentinels (never valid backup names), see handleBackupActions.
	// Splitting the restore into /api/backups/{name}/restore is the kind
	// of "tidy" that breaks every client. Leave it alone.
	r.handle("/api/backups", r.protected(r.tablesOr(r.handleBackupsTables, r.handleBackups)))
	r.handle("/api/backups/", r.protected(r.tablesOr(r.handleBackupActionsTables, r.handleBackupActions)))

	// App settings routes (admin-only). GET lists every setting with its
	// definition + current value; PUT /api/settings/{key} updates one.
	r.handle("/api/settings", r.protected(r.handleSettingsList))
	r.handle("/api/about", r.protected(r.handleGetAbout))
	r.handle("/api/upload-limits", r.protected(r.handleUploadLimits))
	r.handle("/api/settings/", r.protected(r.handleSetting))
	// Restart HOPS (admin): applies the settings marked "Applies after restart".
	r.handle("/api/restart", r.protected(r.handleRestart))
	// Who else a restart, a restore or a factory reset reaches (admin): the confirm's "Also affected".
	r.handle("/api/also-affected", r.protected(r.handleAlsoAffected))
	// Public: proof that a new start of HOPS answers here (server_state.go).
	r.handle("/api/restart-probe.png", r.handleRestartProbe)

	// Recent log lines (admin-only, GET only): Settings › Logs.
	r.handle("/api/logs", r.protected(r.handleLogs))
	// Send a test line to the saved syslog server (admin, POST): Settings › Global settings.
	r.handle("/api/syslog/test", r.protected(r.handleSyslogTest))

	// Dead-link report (admin-only, GET only): Settings › Dashboards.
	r.handle("/api/dead-links", r.protected(r.handleDeadLinks))
	// "Check all links now" (admin-only): POST starts a one-off probe of every
	// link tile, GET ?id= polls it, DELETE ?id= cancels it (dead_links_scan.go).
	r.handle("/api/dead-links/check-all", r.protected(r.handleDeadLinksCheckAll))

	// Network discovery routes (admin-only). The collection handler
	// dispatches by method; the item handler parses /{id}/... .
	//
	// Two quirks worth flagging for anyone refactoring:
	//
	// 1. GET /api/discovery/scans/{id} accepts ?resultsSince=<rfc3339>
	//    as a polling cursor. The first call should pass nothing
	//    (returns the full result set); subsequent polls pass the
	//    max createdAt the client has seen, and the server returns
	//    only newer rows. Don't replace this with a bare GET — the
	//    frontend's delta polling depends on the cursor.
	//
	// 2. POST /api/discovery/detectors/reset-bundled looks like a
	//    detector ID but isn't — it's a sentinel that resets every
	//    override at once. handleDiscoveryDetectorsItem peels off
	//    that literal before treating the path segment as an ID.
	// The latest scan, from the tables (phase 3.7b, discovery_scan.go): beside the old scans routes until they go.
	r.handle("/api/discovery/scan", r.protected(r.handleDiscoveryScan))
	r.handle("/api/discovery/scan/file", r.protected(r.handleScanFile))
	r.handle("/api/discovery/scan/cancel", r.protected(r.handleScanCancel))
	r.handle("/api/discovery/scan/diagnostics", r.protected(r.handleScanDiagnostics))
	r.handle("/api/discovery/scan/results/", r.protected(r.handleScanResult))
	r.handle("/api/discovery/scan/add", r.protected(r.handleScanAdd))
	r.handle("/api/discovery/scans", r.protected(r.handleDiscoveryScansCollection))
	r.handle("/api/discovery/scans/", r.protected(r.handleDiscoveryScansItem))
	r.handle("/api/discovery/detectors", r.protected(r.handleDiscoveryDetectorsCollection))
	r.handle("/api/discovery/detectors/", r.protected(r.handleDiscoveryDetectorsItem))
	r.handle("/api/discovery/categories", r.protected(r.handleDiscoveryCategoriesCollection))
	r.handle("/api/discovery/categories/", r.protected(r.handleDiscoveryCategoriesItem))
	r.handle("/api/discovery/diagnostics", r.protected(r.handleDiscoveryDiagnostics))
	r.handle("/api/discovery/suggest-cidr", r.protected(r.handleSuggestCIDR))
	// Sites from a file (file_sites_handlers.go): the upload reads a raw
	// text body of up to 5 MiB (its own limit, bodycap.go).
	r.handle("/api/discovery/file-sites", r.protected(r.handleFileSites))

	// The tile dialog's address lookup (admin-only, POST only): fetches one
	// admin-typed address and suggests a name and icon (lookup_handlers.go).
	r.handle("/api/lookup", r.protected(r.handleLookup))
	// The tile dialog's "does this site open Inside HOPS?" (admin-only, POST
	// only): one guarded request to an admin-typed address (frame_check.go).
	r.handle("/api/frame-check", r.protected(r.handleFrameCheck))

	// The HOPS helper's own routes: no session, no cookies, exempt from
	// CSRF (csrf.go helperRoutes). Pairing takes a one-time code; the link,
	// reports and unpairing take the helper's credential (helpers_link.go).
	for _, h := range []struct {
		pattern string
		fn      http.HandlerFunc
	}{
		{"/api/helpers/pair", r.handleHelperPair},
		{"/api/helpers/link", r.handleHelperLink},
		{"/api/helpers/report", r.handleHelperReport},
		{"/api/helpers/unpair", r.handleHelperUnpair},
	} {
		r.handle(h.pattern, r.helperOnly(h.pattern, h.fn))
	}
	// The install scripts and the helper downloads they fetch
	// (helper_install.go): a valid pairing code (or update key) in the
	// address authorises them; a download also opens to an admin session.
	r.handle("/api/helpers/install.sh", r.handleHelperInstallScript)
	r.handle("/api/helpers/install.ps1", r.handleHelperInstallScript)
	r.handle("/api/helpers/uninstall.ps1", r.handleHelperUninstallScript)
	r.handle(helperDownloadPrefix, r.handleHelperDownload)
	// Settings › HOPS helpers (admin): the computers, their actions,
	// pairing codes (POST /api/helpers/codes), install info and the
	// HOPS address for helpers.
	r.handle("/api/helpers", r.protected(r.handleHelpersList))
	r.handle("/api/helpers/", r.protected(r.handleHelperItem))

	// SSH script runs, by tile (script_runs.go). Public like the dashboards
	// they are on; a signed-in-only tile's runs need a session, and a
	// signed-in caller's POSTs the CSRF token.
	r.handle("/api/runs", r.handleRuns)
	r.handle("/api/runs/", r.handleRunItem)

	// Icon management routes
	// The icon and picture libraries are admin-only (Task 93): an icon found for a tile is named after the
	// tile, so a public list would name tiles on Admin only dashboards. Tiles show their pictures through
	// the file routes below (/icons/, /backgrounds/, /presets/, /api/icons/dashboard/, /api/icons/iconify/), which stay public.
	// Once the tables hold the data (phase 3.4, pictures_tables.go), every one of these is answered from them only.
	r.handle("/api/icon-categories", r.adminRead(r.tablesOr(r.categoriesList(iconRoutes), r.handleGetIconCategories), map[string]http.HandlerFunc{
		http.MethodPost: r.tablesOr(r.categoriesList(iconRoutes), r.handleCreateIconCategory),
	}))
	r.handle("/api/icon-categories/", r.protected(r.tablesOr(r.categoryEntry(iconRoutes, "/api/icon-categories/"), r.handleIconCategoryActions)))
	r.handle("/api/icons", r.adminRead(r.tablesOr(r.picturesList(iconRoutes), r.handleGetIcons), nil))
	r.handle("/api/icons/upload", r.protected(r.tablesOr(r.picturesUpload(iconRoutes), r.handleUploadIcon)))
	// A page's own icon (the lookup's candidate) saved to the icon library when a tile is made with it.
	r.handle("/api/icons/found", r.protected(r.tablesOr(r.foundIconFromTables, r.handleFoundIcon)))
	r.handle("/api/icons/from-address", r.protected(r.tablesOr(r.picturesFromAddress(iconRoutes, r.handleIconFromAddress), r.handleIconFromAddress)))
	// Where each uploaded icon is used (admin-only, GET only): Settings › Icons.
	r.handle("/api/icons/usage", r.protected(r.tablesOr(r.picturesUsage(iconRoutes), r.handleIconUsage)))
	// What ships with HOPS, counted from the real sources (admin-only, GET only).
	r.handle("/api/icons/", r.protected(r.tablesOr(r.picturesEntry(iconRoutes, "/api/icons/"), r.handleIconActions)))

	// Serve uploaded icons from data directory
	r.handle("/icons/", r.serveIcons)

	// Serve dashboard icons (from homarr-labs/dashboard-icons)
	r.handle("/api/icons/dashboard/", r.serveDashboardIcons)
	// Every built-in icon set's icons (Material Design, Simple Icons, Font Awesome, Iconoir), in the Iconify API's form (icons_iconify.go). Public, like
	// the Dashboard Icons: a tile's icon must draw for a visitor, and the answer carries no names.
	r.handle("/api/icons/iconify/", r.serveIconifySet)

	// Background image routes: the list (GET), upload, update and delete are
	// all admin-only (protected); the picture files are public (/backgrounds/).
	r.handle("/api/backgrounds", r.adminRead(r.tablesOr(r.picturesList(backgroundRoutes), r.handleListBackgrounds), map[string]http.HandlerFunc{
		http.MethodPost: r.tablesOr(r.picturesUpload(backgroundRoutes), r.handleUploadBackground),
	}))
	// Where each background picture is used, and each upload's size (admin-only, GET only): Settings › Backgrounds.
	r.handle("/api/backgrounds/usage", r.protected(r.tablesOr(r.picturesUsage(backgroundRoutes), r.handleBackgroundUsage)))
	r.handle("/api/backgrounds/from-address", r.protected(r.tablesOr(r.picturesFromAddress(backgroundRoutes, r.handleBackgroundFromAddress), r.handleBackgroundFromAddress)))
	// Task 195: the pictures HOPS removed because it couldn't copy them in (Settings › Database ›
	// Removed pictures), and Check database's Remove them (admin-only).
	r.handle("/api/pictures/removed", r.protected(r.tablesOr(r.handleRemovedPicturesTables, r.handleRemovedPictures)))
	r.handle("/api/pictures/removed/", r.protected(r.tablesOr(r.handleRemovedPicturesItemTables, r.handleRemovedPicturesItem)))
	r.handle("/api/pictures/outside/remove", r.protected(r.handleRemoveOutside))
	r.handle("/api/backgrounds/categories", r.protected(r.tablesOr(r.categoriesList(backgroundRoutes), r.handleBackgroundCategories)))
	r.handle("/api/backgrounds/categories/", r.protected(r.tablesOr(r.categoryEntry(backgroundRoutes, "/api/backgrounds/categories/"), r.handleBackgroundCategoryActions)))
	r.handle("/api/backgrounds/", r.protected(r.tablesOr(r.picturesEntry(backgroundRoutes, "/api/backgrounds/"), r.handleBackgroundActions)))
	// Serve uploaded backgrounds from data directory
	r.handle("/backgrounds/", r.serveBackgrounds)

	// Serve preset background images from data/presets directory
	r.handle("/presets/", r.servePresets)
	// The admin's own pictures, by fingerprint (data rework phase 3.1, tables_read.go).
	r.handle(picturesPrefix, r.servePictures)

	// Static file serving (frontend) with SPA support
	r.handle("/", r.serveSPA)
}

// handleBackgroundActions routes PUT and DELETE for individual backgrounds
func (r *Router) handleBackgroundActions(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodPut:
		r.handleUpdateBackgroundImage(w, req)
	case http.MethodDelete:
		r.handleDeleteBackground(w, req)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// setAssetCSP locks down an asset response so that an SVG (uploaded by a user
// or imported from a third-party icon set) cannot execute script even when
// navigated to directly. `<img>` embedding is unaffected — img never runs SVG
// script. `sandbox` and `default-src 'none'` together neutralize scripts and
// event handlers; inline styles are kept so icons still render correctly.
func setAssetCSP(w http.ResponseWriter) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
}

// serveBackgrounds serves uploaded background images from the data directory
func (r *Router) serveBackgrounds(w http.ResponseWriter, req *http.Request) {
	// Extract filename from path
	filename := filepath.Base(req.URL.Path)

	// Construct path to backgrounds directory
	backgroundsDir := filepath.Join(r.config.DataDir, "backgrounds")
	filePath := filepath.Join(backgroundsDir, filename)
	// Only image files are served: anything else on disk (e.g. planted by an
	// older import) is never served as text/html.
	if !database.AllowedImageExt("backgrounds", strings.ToLower(filepath.Ext(filename))) {
		http.NotFound(w, req)
		return
	}

	setAssetCSP(w)

	// Serve the file
	http.ServeFile(w, req, filePath)
}

// servePresets serves preset background images from the embedded
// filesystem. They are stored as WebP; the /presets/<name>.jpg URLs saved
// layouts hold find their picture by name (assets.PresetFile).
func (r *Router) servePresets(w http.ResponseWriter, req *http.Request) {
	filename := filepath.Base(req.URL.Path)
	setAssetCSP(w)
	stored, ok := assets.PresetFile(filename)
	if !ok {
		http.NotFound(w, req)
		return
	}

	// A release can change a preset's picture (3.2: Orange glow, Raspberry Pi)
	// while its stored URL stays the same. The UI draws it with ?v=<hash of
	// the presets> (frontend: utils/presetUrl.ts), safe to cache for a year.
	// Without a version it must revalidate (ETag of its bytes, 304 when
	// unchanged), so no browser keeps an old picture.
	if req.URL.Query().Get("v") != "" {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
		if tag, ok := presetETag(stored); ok {
			w.Header().Set("ETag", tag)
		}
	}
	w.Header().Set("Content-Type", "image/webp")

	http.ServeFileFS(w, req, assets.Presets, stored)
}

// presetETags caches each stored preset's ETag (a hash of its bytes; they
// are embedded, so they never change while HOPS runs).
var presetETags sync.Map

func presetETag(stored string) (string, bool) {
	if v, ok := presetETags.Load(stored); ok {
		return v.(string), true
	}
	b, err := fs.ReadFile(assets.Presets, stored)
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(b)
	tag := `"` + hex.EncodeToString(sum[:12]) + `"`
	presetETags.Store(stored, tag)
	return tag, true
}

// serveIcons serves uploaded icon images from the data/icons directory
func (r *Router) serveIcons(w http.ResponseWriter, req *http.Request) {
	// Extract filename from path
	filename := filepath.Base(req.URL.Path)

	// Construct path to icons directory
	iconsDir := filepath.Join(r.config.DataDir, "icons")
	filePath := filepath.Join(iconsDir, filename)
	// Only image files are served: anything else on disk (e.g. planted by an
	// older import) is never served as text/html.
	if !database.AllowedImageExt("icons", strings.ToLower(filepath.Ext(filename))) {
		http.NotFound(w, req)
		return
	}

	// Set cache headers for uploaded icons
	w.Header().Set("Cache-Control", "public, max-age=86400")
	setAssetCSP(w)

	// Serve the file
	http.ServeFile(w, req, filePath)
}

// serveDashboardIcons serves SVG icons from the embedded dashboard-icons
// collection. They are stored gzip-compressed and go out as stored to a
// client that accepts gzip (assets.DashboardIcons.Serve).
func (r *Router) serveDashboardIcons(w http.ResponseWriter, req *http.Request) {
	// Extract filename from path: /api/icons/dashboard/proxmox.svg -> proxmox.svg
	filename := filepath.Base(req.URL.Path)

	// Set appropriate content type for SVG
	if filepath.Ext(filename) == ".svg" {
		w.Header().Set("Content-Type", "image/svg+xml")
	}

	// A release can change a packaged icon's bytes (3.2 redraws the HOPS
	// icon) while its stored URL stays the same. The UI asks for it with
	// ?v=<hash of the icon set> (frontend: utils/packagedIcon.ts), which is
	// safe to cache for a year. Without a version it must revalidate (ETag of
	// its bytes, 304 when unchanged), so no browser keeps an old picture.
	if req.URL.Query().Get("v") != "" {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	setAssetCSP(w)

	if err := assets.DashboardIcons.Serve(w, req, "dashboard-icons/"+filename); err != nil {
		w.Header().Del("Cache-Control")
		w.Header().Del("Content-Type")
		http.NotFound(w, req)
	}
}

// serveSPA serves the Single Page Application with fallback to index.html.
//
// The UI is embedded into the binary, so the default path serves from the
// embedded filesystem. In a `-tags dev` build only, a --frontend directory
// serves the UI from disk instead (see spa_dev.go); release builds have no
// such path.
func (r *Router) serveSPA(w http.ResponseWriter, req *http.Request) {
	// An /api/ address no route claims (one that was removed, like the icon
	// fingerprints) is a JSON 404, never the web page with a 200: a caller
	// must not read "gone" as success.
	if strings.HasPrefix(req.URL.Path, "/api/") {
		writeJSONError(w, "That's no longer on HOPS. Reload the page.", http.StatusNotFound)
		return
	}
	if serveSPADev(w, req) {
		return
	}
	serveSPAFromFS(w, req, spaFS)
}

// serveSPAFromFS serves the SPA from a packed filesystem (the embedded
// build; a dev build's --frontend directory), falling back to index.html for
// unknown paths so the browser-side router can take over. A text file stored
// compressed goes out as stored to a client that accepts gzip.
func serveSPAFromFS(w http.ResponseWriter, req *http.Request, fsys *packedfs.FS) {
	// io/fs paths are slash-separated and must not begin with "/".
	name := strings.TrimPrefix(path.Clean(req.URL.Path), "/")
	if name == "" || name == "." {
		name = "index.html"
	}

	if fi, err := fsys.Stat(name); err == nil && !fi.IsDir() {
		// SvelteKit content-hashes everything under _app/immutable/, so those
		// are safe to cache forever; index.html, the manifest and the service
		// worker must stay fresh.
		if strings.HasPrefix(name, "_app/immutable/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if fsys.Serve(w, req, name) == nil {
			return
		}
	}

	// Unknown path → SPA client-side route. Serve index.html.
	if fsys.Serve(w, req, "index.html") != nil {
		http.Error(w, "This HOPS was built without its web pages (index.html is missing).", http.StatusInternalServerError)
	}
}

// statusWriter wraps http.ResponseWriter to capture the status code
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (sw *statusWriter) WriteHeader(code int) {
	sw.status = code
	sw.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the underlying writer, so a
// streaming response (a helper's link, a run's events) can flush and set
// write deadlines through this middleware.
func (sw *statusWriter) Unwrap() http.ResponseWriter { return sw.ResponseWriter }

// recoverMiddleware catches panics that escape handlers and logs them
// with method + path + traceback before emitting a generic 500. Without
// this, a panic in any handler kills the goroutine, leaves the client
// hanging, and produces zero log output — the worst kind of "what
// happened?" production bug. The traceback is captured via
// runtime/debug.Stack() and logged at ERROR; the client never sees it.
//
// Ordering matters: this runs BEFORE the logging middleware so the
// 500 response still gets logged with its proper status code by the
// outer logger.
func (r *Router) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("panic in handler",
					"component", "http",
					"method", req.Method,
					"path", req.URL.Path,
					"panic", fmt.Sprintf("%v", rec),
					"stack", string(debug.Stack()),
				)
				// Use writeJSONError if response not started; otherwise
				// the client already has partial bytes and we just log.
				// http.ResponseWriter has no "headersSent" check, so
				// attempt the write and ignore "already wrote" failures
				// (the existing logging middleware records the final
				// status either way).
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"Internal server error","status":500}`))
			}
		}()
		next.ServeHTTP(w, req)
	})
}

// loggingMiddleware logs all HTTP requests
func (r *Router) loggingMiddleware(next http.Handler) http.Handler {
	// Static file extensions to skip logging
	staticExts := []string{".js", ".css", ".svg", ".png", ".jpg", ".jpeg", ".gif", ".ico", ".woff", ".woff2", ".ttf", ".map"}

	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// Skip logging for static assets
		path := req.URL.Path
		for _, ext := range staticExts {
			if strings.HasSuffix(path, ext) {
				next.ServeHTTP(w, req)
				return
			}
		}

		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, req)
		// The Logs page's own reads (every 5 s with auto-refresh) are logged
		// at debug, so they don't push the lines it shows out of the buffer.
		level := slog.LevelInfo
		if path == "/api/logs" && req.Method == http.MethodGet {
			level = slog.LevelDebug
		}
		// A helper reports run output up to ten times a second per run:
		// debug, so it doesn't flood the Logs page (failures are logged
		// by the handler itself).
		if path == "/api/helpers/report" && sw.status < 400 {
			level = slog.LevelDebug
		}
		// Every page showing a dashboard with SSH script tiles asks what is
		// running there every few seconds: debug, like the Logs page's reads.
		// The same pages ask whether the tiles' computers are connected (the
		// tiles' dots) every 15 s.
		if (path == "/api/runs" || path == "/api/runs/computers") && req.Method == http.MethodGet && sw.status < 400 {
			level = slog.LevelDebug
		}
		slog.Log(req.Context(), level, "http request",
			"method", req.Method,
			"path", path,
			"status", sw.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

// corsMiddleware rejects cross-origin preflight requests. HOPS has no
// cross-origin clients today — the SPA is served from the same origin as the
// API — so preflight OPTIONS get a 403 and no Access-Control-* headers are
// emitted. If cross-origin access is ever needed, this is the place to surface
// it (likely as a new settings entry rather than re-introducing the dead
// AllowedOrigins config field).
func (r *Router) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodOptions {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, req)
	})
}

// securityHeadersMiddleware adds the browser security headers (csp.go) to
// every response. Asset handlers (serveIcons/serveBackgrounds/servePresets/
// serveDashboardIcons) then overwrite the CSP with the stricter setAssetCSP
// sandbox policy.
func (r *Router) securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		setSecurityHeaders(w, withOwnHostImages(r.appCSP, req, r.imgSrcPorts()))
		next.ServeHTTP(w, req)
	})
}

// isStateChangingMethod: anything but GET, HEAD and OPTIONS.
func isStateChangingMethod(m string) bool {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// authMiddleware validates session token for protected routes
func (r *Router) authMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		sessionID := extractSessionID(req)
		if sessionID == "" {
			writeJSONError(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		// Idle sign-out (auth.session_idle_hours): only state-changing requests
		// count as the admin using HOPS. Reads, including every background
		// poll (logs auto-refresh, scan progress, dead links, the auth check,
		// GET /api/config), never extend a session, so a left-open tab still
		// idles out. Login and a password change start a fresh session.
		validate := r.authService.ValidateSession
		if isStateChangingMethod(req.Method) {
			validate = r.authService.ValidateSessionActivity
		}
		userID, err := validate(sessionID)
		if errors.Is(err, auth.ErrSessionStore) {
			// Couldn't check, which is not "signed out" (Task 162, H2).
			writeSessionStoreError(w, err)
			return
		}
		if err != nil {
			writeJSONError(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		// Enforce the forced-password-change gate server-side. While the
		// account still owes a password change, every protected route is
		// blocked except the ones needed to actually change it or log out —
		// the frontend redirect alone is not a security control.
		if !passwordChangeExemptPath(req.URL.Path) {
			mustChange, err := r.authService.MustChangePassword(userID)
			if errors.Is(err, auth.ErrSessionStore) {
				writeSessionStoreError(w, err)
				return
			}
			if err != nil {
				writeJSONError(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			if mustChange {
				writeJSONError(w, "Set a new password first: Settings › Password.", http.StatusForbidden)
				return
			}
		}

		next(w, req)
	}
}

// passwordChangeExemptPath reports whether a protected route stays reachable
// while the authenticated user still owes a forced password change.
func passwordChangeExemptPath(path string) bool {
	switch path {
	case "/api/auth/change-password", "/api/auth/logout":
		return true
	default:
		return false
	}
}

// newBootID is a random id for this start of the router: GET /api/health
// carries it, so a client can tell HOPS restarted (it changes) without
// comparing uptimes. Not a secret. If the random source fails, the start
// time stands in (still different on every start).
func newBootID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b)
}
