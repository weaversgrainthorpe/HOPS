package settings

import (
	"database/sql"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/weaversgrainthorpe/HOPS/internal/syslogsend"
)

// newTestService opens an in-memory SQLite DB, creates the app_settings
// table, and returns a fresh settings.Service. The schema is duplicated here
// rather than imported from internal/database to avoid a circular dep.
func newTestService(t *testing.T) *Service {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE app_settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	s, err := New(db)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s
}

// --- schema integrity ---

func TestEveryKeyHasADefinition(t *testing.T) {
	// Every Key* constant in this package must have a corresponding entry
	// in Definitions, otherwise consumers calling settings.Get(KeyFoo) get
	// an empty string with no error.
	keys := []string{
		KeyServerPort, KeyServerListen, KeyLogLevel, KeyProxyTrustedCIDRs,
		KeyAuthLoginRateLimitPerMin, KeyAuthSessionLifetimeHours, KeyAuthSessionIdleHours,
		KeyEditModeIdleTimeoutMinutes,
		KeyStatusChecksEnabled, KeyStatusCheckIntervalMinutes, KeyStatusCheckTimeoutSeconds, KeyStatusDeadAfterHours,
		KeyUploadMaxBytesImport, KeyUploadMaxBytesBackground, KeyUploadMaxBytesIcon, KeyUploadMaxBytesBackup,
		KeyHTTPReadHeaderTimeoutSeconds, KeyHTTPReadTimeoutSeconds,
		KeyHTTPWriteTimeoutSeconds, KeyHTTPIdleTimeoutSeconds,
		KeyDiscoveryMaxParallelProbes, KeyDiscoveryPerHostTimeoutSecs, KeyDiscoveryMaxScanMinutes, KeyDiscoveryDomain,
		KeyFoldersAnimatedBackgrounds, KeyDisplayAnimations, KeyDisplaySignedOutButtons, KeyDisplayStickyBars, KeyDisplayDateStyle, KeyTimeZone, KeyBackupCount,
		KeySyslogEnabled, KeySyslogServer, KeySyslogPort, KeySyslogProtocol, KeySyslogMinLevel, KeySyslogCertificate,
	}
	for _, k := range keys {
		if _, ok := defByKey[k]; !ok {
			t.Errorf("Key constant %q has no entry in Definitions", k)
		}
	}
	if len(keys) != len(Definitions) {
		t.Errorf("key-constant count (%d) != Definitions count (%d) — one drifted from the other", len(keys), len(Definitions))
	}
}

func TestDefinitionDefaultsValidate(t *testing.T) {
	// Each Definition.Default must pass its own validator, otherwise New()
	// fails to seed a fresh DB and the service won't start.
	for _, d := range Definitions {
		if err := validate(d, d.Default); err != nil {
			t.Errorf("%s: default %q fails its own validator: %v", d.Key, d.Default, err)
		}
	}
}

// --- New / seedAndLoad ---

func TestNewSeedsAllDefaults(t *testing.T) {
	s := newTestService(t)
	for _, d := range Definitions {
		if got := s.Get(d.Key); got != d.Default {
			t.Errorf("%s: after seed expected %q, got %q", d.Key, d.Default, got)
		}
	}
}

func TestNewLoadsExistingRows(t *testing.T) {
	// A pre-seeded DB row must be honoured rather than overwritten by the
	// default on next start (idempotent re-init).
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO app_settings (key, value) VALUES (?, ?)`, KeyServerPort, "9090"); err != nil {
		t.Fatal(err)
	}

	s, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Get(KeyServerPort); got != "9090" {
		t.Errorf("expected pre-seeded value 9090 to be preserved, got %q", got)
	}
}

// --- Get / Set ---

func TestSetPersistsAndCaches(t *testing.T) {
	s := newTestService(t)
	if err := s.Set(KeyServerPort, "9000"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got := s.Get(KeyServerPort); got != "9000" {
		t.Errorf("cache: expected 9000, got %q", got)
	}
	// Reload from the DB to confirm persistence.
	s2, err := New(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.Get(KeyServerPort); got != "9000" {
		t.Errorf("DB: expected 9000 after reload, got %q", got)
	}
}

func TestSetRejectsUnknownKey(t *testing.T) {
	s := newTestService(t)
	err := s.Set("does.not.exist", "whatever")
	if err == nil {
		t.Fatal("expected error for unknown key")
	}
	if !strings.Contains(err.Error(), "unknown setting") {
		t.Errorf("error should mention unknown setting, got: %v", err)
	}
}

// --- Subscribe ---

func TestSubscribeFiresOnSet(t *testing.T) {
	s := newTestService(t)
	var received atomic.Value
	var calls atomic.Int32
	s.Subscribe(KeyLogLevel, func(v string) {
		received.Store(v)
		calls.Add(1)
	})

	if err := s.Set(KeyLogLevel, "debug"); err != nil {
		t.Fatal(err)
	}
	if got := received.Load(); got != "debug" {
		t.Errorf("subscriber got %v, want \"debug\"", got)
	}
	if calls.Load() != 1 {
		t.Errorf("subscriber called %d times, want 1", calls.Load())
	}

	// Subscribers for different keys must not cross-fire.
	if err := s.Set(KeyServerPort, "9000"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Errorf("subscriber on log.level fired for server.port change (%d calls)", calls.Load())
	}
}

func TestSubscribeMultipleListeners(t *testing.T) {
	s := newTestService(t)
	var hits atomic.Int32
	for i := 0; i < 3; i++ {
		s.Subscribe(KeyLogLevel, func(string) { hits.Add(1) })
	}
	if err := s.Set(KeyLogLevel, "warn"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 3 {
		t.Errorf("expected 3 listener invocations, got %d", hits.Load())
	}
}

// --- Validation ---

func TestValidateInt(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   string
		wantErr bool
	}{
		{"valid port", KeyServerPort, "8080", false},
		{"min boundary", KeyServerPort, "1", false},
		{"max boundary", KeyServerPort, "65535", false},
		{"below min", KeyServerPort, "0", true},
		{"above max", KeyServerPort, "65536", true},
		{"non-numeric", KeyServerPort, "abc", true},
		{"empty", KeyServerPort, "", true},
		{"rate limit valid", KeyAuthLoginRateLimitPerMin, "100", false},
		{"rate limit above max", KeyAuthLoginRateLimitPerMin, "10000", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			def := defByKey[tt.key]
			err := validate(def, tt.value)
			if (err != nil) != tt.wantErr {
				t.Errorf("validate(%s, %q): wantErr=%v, got %v", tt.key, tt.value, tt.wantErr, err)
			}
		})
	}
}

func TestValidateLogLevel(t *testing.T) {
	tests := []struct {
		value   string
		wantErr bool
	}{
		{"debug", false}, {"info", false}, {"warn", false}, {"error", false},
		{"DEBUG", false}, // case-insensitive via ToLower
		{"trace", true},
		{"", true},
	}
	for _, tt := range tests {
		def := defByKey[KeyLogLevel]
		err := validate(def, tt.value)
		if (err != nil) != tt.wantErr {
			t.Errorf("log_level %q: wantErr=%v, got %v", tt.value, tt.wantErr, err)
		}
	}
}

func TestValidateCIDRList(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{"empty array", `[]`, false},
		{"single valid", `["10.0.0.0/8"]`, false},
		{"multiple valid", `["10.0.0.0/8","192.168.1.5/32"]`, false},
		{"ipv6", `["fd00::/8"]`, false},
		{"not JSON", `10.0.0.0/8`, true},
		{"not an array", `{"cidr":"10.0.0.0/8"}`, true},
		{"contains invalid CIDR", `["10.0.0.0/8","not-a-cidr"]`, true},
		{"missing slash", `["10.0.0.0"]`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			def := defByKey[KeyProxyTrustedCIDRs]
			err := validate(def, tt.value)
			if (err != nil) != tt.wantErr {
				t.Errorf("cidr_list %q: wantErr=%v, got %v", tt.value, tt.wantErr, err)
			}
		})
	}
}

func TestSetRejectsInvalidValue(t *testing.T) {
	s := newTestService(t)
	if err := s.Set(KeyServerPort, "99999"); err == nil {
		t.Fatal("expected validation error for port 99999")
	}
	// The cache must not have been mutated on validation failure.
	if got := s.Get(KeyServerPort); got != "8080" {
		t.Errorf("after failed Set, cache should still be default 8080, got %q", got)
	}
}

// --- typed accessors ---

func TestGetIntReturnsParsed(t *testing.T) {
	s := newTestService(t)
	if got := s.GetInt(KeyServerPort); got != 8080 {
		t.Errorf("GetInt default: expected 8080, got %d", got)
	}
	if err := s.Set(KeyAuthLoginRateLimitPerMin, "42"); err != nil {
		t.Fatal(err)
	}
	if got := s.GetInt(KeyAuthLoginRateLimitPerMin); got != 42 {
		t.Errorf("GetInt after Set: expected 42, got %d", got)
	}
}

func TestGetStringListEmpty(t *testing.T) {
	s := newTestService(t)
	if got, err := s.GetStringList(KeyProxyTrustedCIDRs); err != nil || len(got) != 0 {
		t.Errorf("default trusted_cidrs should be empty, got %v", got)
	}
}

func TestGetStringListPopulated(t *testing.T) {
	s := newTestService(t)
	if err := s.Set(KeyProxyTrustedCIDRs, `["10.0.0.0/8","192.168.1.5/32"]`); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetStringList(KeyProxyTrustedCIDRs)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"10.0.0.0/8", "192.168.1.5/32"}
	if len(got) != len(want) {
		t.Fatalf("expected %d entries, got %d (%v)", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d]: expected %q, got %q", i, want[i], got[i])
		}
	}
}

// --- concurrency ---

func TestConcurrentReadsAndWrites(t *testing.T) {
	// Stress the RWMutex on Get / Set. Race detector (run with -race) is
	// the real value here — this test just needs to exercise the paths.
	s := newTestService(t)
	const goroutines = 8
	const iterations = 200
	var wg sync.WaitGroup
	wg.Add(goroutines * 2)

	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				_ = s.Get(KeyServerPort)
				_ = s.All()
			}
		}()
		go func(id int) {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				// Each goroutine writes a port in the valid range, modulated
				// to vary the value.
				v := strconv.Itoa(8000 + (id*iterations+j)%1000)
				_ = s.Set(KeyServerPort, v)
			}
		}(i)
	}
	wg.Wait()
}

func TestBoolSetting(t *testing.T) {
	s := newTestService(t)
	if !s.GetBool(KeyStatusChecksEnabled) {
		t.Fatal("status.checks_enabled should default to true")
	}
	for _, bad := range []string{"", "yes", "1", "TRUE", "on"} {
		if err := s.Set(KeyStatusChecksEnabled, bad); err == nil {
			t.Errorf("Set(%q) should be rejected", bad)
		}
	}
	if err := s.Set(KeyStatusChecksEnabled, "false"); err != nil {
		t.Fatalf("Set(false): %v", err)
	}
	if s.GetBool(KeyStatusChecksEnabled) {
		t.Error("GetBool should be false after Set(false)")
	}
}

func TestEnumSetting(t *testing.T) {
	// No current setting is an enum (layout.default_mode was the only one,
	// removed); the type is still checked exactly.
	def := Definition{Key: "test.enum", Type: "enum", Default: "a", Enum: []string{"a", "b"}}
	for _, bad := range []string{"a ", "c", "", "A"} {
		if err := validate(def, bad); err == nil {
			t.Errorf("validate(%q) should be rejected", bad)
		}
	}
	if err := validate(def, "b"); err != nil {
		t.Fatalf("validate(b): %v", err)
	}
	s := newTestService(t)
	if err := s.Validate("no.such.key", "x"); err == nil {
		t.Error("Validate of unknown key should error")
	}
}

// Free layout is gone, so is the layout.default_mode setting.
func TestLayoutDefaultModeRemoved(t *testing.T) {
	s := newTestService(t)
	if _, ok := s.Definition("layout.default_mode"); ok {
		t.Error("layout.default_mode is still a setting")
	}
}

// --- upload limits ---

func TestUploadLimitBoundsAndDefaults(t *testing.T) {
	const mb = 1 << 20
	cases := []struct {
		key           string
		def, min, max int
	}{
		{KeyUploadMaxBytesImport, 50 * mb, 1 * mb, 200 * mb},
		{KeyUploadMaxBytesBackground, 25 * mb, 1 * mb, 100 * mb},
		{KeyUploadMaxBytesIcon, 2 * mb, 1 * mb, 10 * mb},
		// A backup with its pictures is often bigger than an import; it streams to disk, never memory.
		{KeyUploadMaxBytesBackup, 500 * mb, 1 * mb, 1024 * mb},
	}
	for _, c := range cases {
		d := defByKey[c.key]
		if d.Default != strconv.Itoa(c.def) || d.Min != c.min || d.Max != c.max {
			t.Errorf("%s: default/min/max = %s/%d/%d, want %d/%d/%d", c.key, d.Default, d.Min, d.Max, c.def, c.min, c.max)
		}
		if err := validate(d, strconv.Itoa(c.max+1)); err == nil {
			t.Errorf("%s: a value above the ceiling must be refused", c.key)
		}
		if err := validate(d, strconv.Itoa(c.min-1)); err == nil {
			t.Errorf("%s: a value below 1 MB must be refused", c.key)
		}
	}
}

func newServiceWithRows(t *testing.T, rows map[string]string) (*Service, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME)`); err != nil {
		t.Fatal(err)
	}
	for k, v := range rows {
		if _, err := db.Exec(`INSERT INTO app_settings (key, value) VALUES (?, ?)`, k, v); err != nil {
			t.Fatal(err)
		}
	}
	s, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	return s, db
}

func TestStoredUploadLimitAboveCeilingIsClampedOnLoad(t *testing.T) {
	s, _ := newServiceWithRows(t, map[string]string{
		KeyUploadMaxBytesImport: strconv.Itoa(1 << 30), // the old 1 GB ceiling
		KeyUploadMaxBytesIcon:   strconv.Itoa(2048),    // under the new 1 MB floor
	})
	if got := s.GetInt(KeyUploadMaxBytesImport); got != 200<<20 {
		t.Errorf("import limit = %d, want clamped to %d", got, 200<<20)
	}
	if got := s.GetInt(KeyUploadMaxBytesIcon); got != 1<<20 {
		t.Errorf("icon limit = %d, want raised to %d", got, 1<<20)
	}
	adj := s.Adjustments()
	if adj[KeyUploadMaxBytesImport] != strconv.Itoa(1<<30) {
		t.Errorf("import adjustment = %q, want the stored value %d", adj[KeyUploadMaxBytesImport], 1<<30)
	}
	if adj[KeyUploadMaxBytesIcon] != "2048" {
		t.Errorf("icon adjustment = %q, want 2048", adj[KeyUploadMaxBytesIcon])
	}
	if _, ok := adj[KeyUploadMaxBytesBackground]; ok {
		t.Errorf("background was in range and must not be reported as adjusted")
	}
}

func TestSavingAClampedSettingClearsTheNotice(t *testing.T) {
	s, db := newServiceWithRows(t, map[string]string{KeyUploadMaxBytesImport: strconv.Itoa(1 << 30)})
	if err := s.Set(KeyUploadMaxBytesImport, strconv.Itoa(200<<20)); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Adjustments()[KeyUploadMaxBytesImport]; ok {
		t.Error("the notice must clear once the admin saves the setting")
	}
	var stored string
	if err := db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, KeyUploadMaxBytesImport).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != strconv.Itoa(200<<20) {
		t.Errorf("stored = %q after save", stored)
	}
}

func TestClampedValueStaysVisibleUntilSaved(t *testing.T) {
	// The clamp is not written back on load, so the notice survives a restart
	// until the admin has seen it and saved the setting.
	_, db := newServiceWithRows(t, map[string]string{KeyUploadMaxBytesBackground: strconv.Itoa(500 << 20)})
	s2, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	if s2.Adjustments()[KeyUploadMaxBytesBackground] != strconv.Itoa(500<<20) {
		t.Error("after a restart the clamp notice must still be reported")
	}
	if s2.GetInt(KeyUploadMaxBytesBackground) != 100<<20 {
		t.Error("after a restart the clamped value must still be in force")
	}
}

// --- A setting still at its previous default moves to the new default ---

// v221Rows is the upload part of a v2.2.1 app_settings table left at its
// defaults (v2.2.1 seeded every key), plus a few other v2.2.1 rows.
func v221Rows() map[string]string {
	return map[string]string{
		KeyServerPort:               "8080",
		KeyLogLevel:                 "info",
		KeyAuthLoginRateLimitPerMin: "20",
		KeyUploadMaxBytesImport:     "52428800",
		KeyUploadMaxBytesBackground: "52428800",
		KeyUploadMaxBytesIcon:       "8388608",
	}
}

func storedSetting(t *testing.T, db *sql.DB, key string) string {
	t.Helper()
	var v string
	if err := db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestUntouchedOldDefaultsMoveToTheNewDefaults(t *testing.T) {
	s, db := newServiceWithRows(t, v221Rows())
	if got := s.GetInt(KeyUploadMaxBytesBackground); got != 25*MB {
		t.Errorf("background = %d, want the new default %d", got, 25*MB)
	}
	if got := s.GetInt(KeyUploadMaxBytesIcon); got != 2*MB {
		t.Errorf("icon = %d, want the new default %d", got, 2*MB)
	}
	if got := s.GetInt(KeyUploadMaxBytesImport); got != 50*MB {
		t.Errorf("import = %d, want 50 MB (its default did not change)", got)
	}
	// Written back, so the page no longer shows "Default 25 MB" beside 50 MB.
	if v := storedSetting(t, db, KeyUploadMaxBytesBackground); v != strconv.Itoa(25*MB) {
		t.Errorf("stored background = %s", v)
	}
	if v := storedSetting(t, db, KeyUploadMaxBytesIcon); v != strconv.Itoa(2*MB) {
		t.Errorf("stored icon = %s", v)
	}
	want := []DefaultMove{
		{Key: KeyUploadMaxBytesBackground, From: 50 * MB, To: 25 * MB},
		{Key: KeyUploadMaxBytesIcon, From: 8 * MB, To: 2 * MB},
	}
	if got := s.DefaultMoves(); !equalMoves(got, want) {
		t.Errorf("DefaultMoves = %+v, want %+v", got, want)
	}
	if len(s.Adjustments()) != 0 {
		t.Errorf("a moved default is not a clamp: %v", s.Adjustments())
	}
}

func TestAdminSetUploadLimitsAreLeftAlone(t *testing.T) {
	rows := v221Rows()
	rows[KeyUploadMaxBytesBackground] = strconv.Itoa(40 * MB)
	rows[KeyUploadMaxBytesIcon] = "8388607" // one byte off the old default: changed by the admin
	s, db := newServiceWithRows(t, rows)
	if v := storedSetting(t, db, KeyUploadMaxBytesBackground); v != strconv.Itoa(40*MB) {
		t.Errorf("admin-set background changed to %s", v)
	}
	if v := storedSetting(t, db, KeyUploadMaxBytesIcon); v != "8388607" {
		t.Errorf("admin-set icon changed to %s", v)
	}
	if got := s.DefaultMoves(); len(got) != 0 {
		t.Errorf("DefaultMoves = %+v, want none", got)
	}
}

func TestDefaultMoveIsIdempotentAndOneTime(t *testing.T) {
	s1, db := newServiceWithRows(t, v221Rows())
	first := s1.DefaultMoves()
	// A second start changes nothing, and still reports the moves (for the
	// notice, until it is dismissed).
	s2, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	if v := storedSetting(t, db, KeyUploadMaxBytesBackground); v != strconv.Itoa(25*MB) {
		t.Errorf("second start: background = %s", v)
	}
	if !equalMoves(s2.DefaultMoves(), first) {
		t.Errorf("second start: DefaultMoves = %+v, want %+v", s2.DefaultMoves(), first)
	}
	// The admin later chooses exactly the old default: that is their choice
	// now, and a restart must not move it again.
	if err := s2.Set(KeyUploadMaxBytesBackground, strconv.Itoa(50*MB)); err != nil {
		t.Fatal(err)
	}
	s3, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	if got := s3.GetInt(KeyUploadMaxBytesBackground); got != 50*MB {
		t.Errorf("an admin's later choice of 50 MB was moved again: %d", got)
	}
}

func TestFreshInstallHasNoDefaultMoves(t *testing.T) {
	s, db := newServiceWithRows(t, nil)
	if got := s.DefaultMoves(); len(got) != 0 {
		t.Errorf("fresh install: DefaultMoves = %+v", got)
	}
	if err := s.Set(KeyUploadMaxBytesIcon, strconv.Itoa(8*MB)); err != nil {
		t.Fatal(err)
	}
	s2, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.GetInt(KeyUploadMaxBytesIcon); got != 8*MB {
		t.Errorf("fresh install then admin chose 8 MB: moved to %d", got)
	}
}

func equalMoves(a, b []DefaultMove) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// "Animations" is a global On / Off / Always setting, On
// by default (Always plays even when the device asks for reduced motion). It is
// GUI-set (Settings › Global settings) and stored like every other setting.
func TestAnimationsSettingIsOnOffAlwaysDefaultOn(t *testing.T) {
	if KeyDisplayAnimations != "display.animations" {
		t.Fatalf("key = %q, want display.animations", KeyDisplayAnimations)
	}
	def, ok := defByKey[KeyDisplayAnimations]
	if !ok {
		t.Fatal("display.animations has no definition")
	}
	if def.Type != "enum" || def.Default != AnimationsOn || def.RestartRequired ||
		strings.Join(def.Enum, ",") != "off,on,always" {
		t.Fatalf("definition = %+v, want enum off/on/always, default on, applies live", def)
	}
	if def.Description == "" {
		t.Fatal("display.animations has no description for the admin UI")
	}
	s := newTestService(t)
	if got := s.Get(KeyDisplayAnimations); got != "on" {
		t.Fatalf("fresh install: animations = %q, want on", got)
	}
	for _, v := range []string{"off", "always", "on"} {
		if err := s.Set(KeyDisplayAnimations, v); err != nil {
			t.Fatalf("Set %q: %v", v, err)
		}
		if got := s.Get(KeyDisplayAnimations); got != v {
			t.Fatalf("after Set %q: %q", v, got)
		}
	}
	for _, bad := range []string{"true", "false", "", "ON"} {
		if err := s.Set(KeyDisplayAnimations, bad); err == nil {
			t.Errorf("Set %q: accepted, want refused", bad)
		}
	}
}

// "Show the edit and Settings buttons when signed out" is a GUI-set bool, On by
// default so nothing changes for anyone who leaves it alone, and applies live.
func TestSignedOutButtonsSettingDefaultsOn(t *testing.T) {
	if KeyDisplaySignedOutButtons != "display.signed_out_buttons" {
		t.Fatalf("key = %q", KeyDisplaySignedOutButtons)
	}
	def, ok := defByKey[KeyDisplaySignedOutButtons]
	if !ok {
		t.Fatal("no definition")
	}
	if def.Type != "bool" || def.Default != "true" || def.RestartRequired {
		t.Fatalf("definition = %+v, want bool, default true, applies live", def)
	}
	// The way back in is said where the setting is.
	want := "To sign in while they're hidden, go to your HOPS address followed by /settings (e.g. http://hops.example.lan:8080/settings) and bookmark it."
	if !strings.Contains(def.Description, want) {
		t.Fatalf("description %q lacks %q", def.Description, want)
	}
	// An installed app has no address bar to type /settings into.
	if app := "The installed HOPS app always shows the gear, since it has no address bar."; !strings.Contains(def.Description, app) {
		t.Fatalf("description %q lacks %q", def.Description, app)
	}
	s := newTestService(t)
	if !s.GetBool(KeyDisplaySignedOutButtons) {
		t.Fatal("fresh install: want on")
	}
	if err := s.Set(KeyDisplaySignedOutButtons, "false"); err != nil {
		t.Fatal(err)
	}
	if s.GetBool(KeyDisplaySignedOutButtons) {
		t.Fatal("after Set false: still on")
	}
}

// "Keep the tabs and Recently used at the top while scrolling" is a GUI-set bool,
// On by default, that applies live; its help says what a short screen keeps.
func TestStickyBarsSettingDefaultsOn(t *testing.T) {
	if KeyDisplayStickyBars != "display.sticky_bars" {
		t.Fatalf("key = %q", KeyDisplayStickyBars)
	}
	def, ok := defByKey[KeyDisplayStickyBars]
	if !ok {
		t.Fatal("no definition")
	}
	if def.Type != "bool" || def.Default != "true" || def.RestartRequired {
		t.Fatalf("definition = %+v, want bool, default true, applies live", def)
	}
	want := "On a short screen (a phone, or a short window) only the tabs stay; Recently used scrolls away to leave room for your tiles."
	if def.Description != want {
		t.Fatalf("description = %q, want %q", def.Description, want)
	}
	s := newTestService(t)
	if !s.GetBool(KeyDisplayStickyBars) {
		t.Fatal("fresh install: want on")
	}
	if err := s.Set(KeyDisplayStickyBars, "false"); err != nil {
		t.Fatal(err)
	}
	if s.GetBool(KeyDisplayStickyBars) {
		t.Fatal("after Set false: still on")
	}
}

// "Date and time style" is a GUI-set choice of four, "named" (18 Nov 2026,
// 14:02) by default, that applies live; anything else is refused.
func TestDateStyleSettingDefaultsNamed(t *testing.T) {
	if KeyDisplayDateStyle != "display.date_style" {
		t.Fatalf("key = %q", KeyDisplayDateStyle)
	}
	def, ok := defByKey[KeyDisplayDateStyle]
	if !ok {
		t.Fatal("no definition")
	}
	if def.Type != "enum" || def.Default != "named" || def.RestartRequired ||
		strings.Join(def.Enum, ",") != "named,numeric,iso,us" {
		t.Fatalf("definition = %+v, want enum named,numeric,iso,us, default named, applies live", def)
	}
	if strings.Count(def.Description, ".") != 1 {
		t.Fatalf("help %q: want one plain sentence", def.Description)
	}
	s := newTestService(t)
	if got := s.Get(KeyDisplayDateStyle); got != "named" {
		t.Fatalf("fresh install: %q, want named", got)
	}
	for _, v := range []string{"numeric", "iso", "us", "named"} {
		if err := s.Set(KeyDisplayDateStyle, v); err != nil {
			t.Fatalf("Set %q: %v", v, err)
		}
		if got := s.Get(KeyDisplayDateStyle); got != v {
			t.Fatalf("after Set %q: %q", v, got)
		}
	}
	for _, bad := range []string{"", "US", "dd/mm/yyyy"} {
		if err := s.Set(KeyDisplayDateStyle, bad); err == nil {
			t.Errorf("Set %q: accepted, want refused", bad)
		}
	}
}

// The old boolean value is migrated on start — true → on, false → off —
// so a saved choice is kept, and the stored row (not just the cache) is rewritten.
func TestAnimationsOldBooleanIsMigrated(t *testing.T) {
	for old, want := range map[string]string{"true": "on", "false": "off", "always": "always", "off": "off"} {
		s, db := newServiceWithRows(t, map[string]string{KeyDisplayAnimations: old})
		if got := s.Get(KeyDisplayAnimations); got != want {
			t.Errorf("stored %q: animations = %q, want %q", old, got, want)
		}
		var stored string
		if err := db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, KeyDisplayAnimations).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if stored != want {
			t.Errorf("stored %q: row now %q, want %q", old, stored, want)
		}
	}
}

// Task 172: one number, Number of backups kept: default 100 (the owner), 3–1000.
func TestBackupCountSetting(t *testing.T) {
	def, ok := defByKey[KeyBackupCount]
	if !ok || def.Type != "int" || def.Default != "100" || def.Min != 3 || def.Max != 1000 || def.ZeroOff {
		t.Fatalf("definition = %+v", def)
	}
	for _, old := range []string{"backup.keep_count", "backup.keep_days", "backup.max_count"} {
		if _, ok := defByKey[old]; ok {
			t.Errorf("%s must be gone from the registry", old)
		}
	}
	s := newTestService(t)
	if s.GetInt(KeyBackupCount) != 100 {
		t.Fatalf("fresh install: %d", s.GetInt(KeyBackupCount))
	}
	if err := s.Set(KeyBackupCount, "2"); err == nil {
		t.Fatal("2 accepted")
	}
	if err := s.Set(KeyBackupCount, "1001"); err == nil {
		t.Fatal("1001 accepted")
	}
	if err := s.Set(KeyBackupCount, "5"); err != nil || s.GetInt(KeyBackupCount) != 5 {
		t.Fatalf("Set 5: %v", err)
	}
	if m := s.BackupCountMove(); m.Upgraded {
		t.Fatalf("a fresh install has no upgrade notice: %+v", m)
	}
}

// Task 172 §3.4, as the owner ruled again on 2026-12-05 ("what it actually had"): 3.0/3.1's three settings move to
// the one number once, and the number is what the old settings actually kept: "Always keep the newest", capped by
// "Never keep more than", inside 3–1000; "Also keep every backup newer than" doesn't change it. An "Always keep the
// newest" that can't be read gives its old default, 10, and is said; the old rows go with the move.
func TestBackupCountMovesFromTheOldSettings(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rows     map[string]string
		want     int
		unmapped bool
	}{
		{"the old defaults keep the newest 10", map[string]string{"backup.keep_count": "10", "backup.keep_days": "0", "backup.max_count": "100"}, 10, false},
		{"keeping by age doesn't change the number", map[string]string{"backup.keep_count": "10", "backup.keep_days": "30", "backup.max_count": "250"}, 10, false},
		{"a ceiling below the newest caps it", map[string]string{"backup.keep_count": "200", "backup.max_count": "150"}, 150, false},
		{"a higher ceiling doesn't raise it", map[string]string{"backup.keep_count": "5", "backup.max_count": "20"}, 5, false},
		{"no newest stored: its old default", map[string]string{"backup.max_count": "1000"}, 10, false},
		{"an unreadable ceiling is the old default ceiling", map[string]string{"backup.keep_count": "50", "backup.max_count": "lots"}, 50, false},
		{"below today's least", map[string]string{"backup.keep_count": "1"}, 3, false},
		{"above today's most", map[string]string{"backup.keep_count": "5000", "backup.max_count": "5000"}, 1000, false},
		{"an unreadable newest: its old default, said", map[string]string{"backup.keep_count": "lots", "backup.max_count": "100"}, 10, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db := newServiceWithRows(t, tc.rows)
			if got := s.GetInt(KeyBackupCount); got != tc.want {
				t.Fatalf("Number of backups kept = %d, want %d", got, tc.want)
			}
			m := s.BackupCountMove()
			if !m.Upgraded || m.To != tc.want || m.Unmapped != tc.unmapped || m.At.IsZero() || m.At.Location() != time.UTC {
				t.Fatalf("move record = %+v", m)
			}
			var n int
			if err := db.QueryRow(`SELECT COUNT(*) FROM app_settings WHERE key IN ('backup.keep_count','backup.keep_days','backup.max_count')`).Scan(&n); err != nil || n != 0 {
				t.Fatalf("the old rows must go with the move: %d %v", n, err)
			}
			// Once: a later start reads the record back and changes nothing.
			if err := s.Set(KeyBackupCount, "7"); err != nil {
				t.Fatal(err)
			}
			again, err := New(db)
			if err != nil {
				t.Fatal(err)
			}
			if again.GetInt(KeyBackupCount) != 7 || again.BackupCountMove() != m {
				t.Fatalf("the move ran again: %d %+v", again.GetInt(KeyBackupCount), again.BackupCountMove())
			}
		})
	}
}

// §5: a saved number that can't be read, or is outside 3–1000, is never used quietly: HOPS
// uses 100 and says so (Adjustments, BackupCountUnreadable).
func TestBackupCountUnreadableIsSaid(t *testing.T) {
	for _, bad := range []string{"lots", "2", "99999"} {
		s, _ := newServiceWithRows(t, map[string]string{KeyBackupCount: bad})
		if s.GetInt(KeyBackupCount) != 100 || !s.BackupCountUnreadable() || s.Adjustments()[KeyBackupCount] != bad {
			t.Fatalf("%q: got %d, unreadable %v, adjustments %v", bad, s.GetInt(KeyBackupCount), s.BackupCountUnreadable(), s.Adjustments())
		}
		if err := s.Set(KeyBackupCount, "50"); err != nil || s.BackupCountUnreadable() {
			t.Fatalf("%q: saving clears it: %v", bad, err)
		}
	}
}

// ZeroOff is explicit: exactly the numeric settings that may be 0 (Min 0) and mean "off" by it. A new numeric
// setting with no minimum must be marked ZeroOff on purpose (or given a minimum), never shown as a tick box by accident.
func TestZeroOffIsExplicit(t *testing.T) {
	numeric := map[string]bool{"int": true, "duration_seconds": true, "duration_minutes": true, "duration_hours": true}
	var got []string
	for _, d := range Definitions {
		if d.ZeroOff {
			got = append(got, d.Key)
			if !numeric[d.Type] || d.Min != 0 {
				t.Errorf("%s: ZeroOff needs a numeric type and Min 0 (type %s, min %d)", d.Key, d.Type, d.Min)
			}
		} else if numeric[d.Type] && d.Min == 0 {
			t.Errorf("%s: a numeric setting with no minimum must say whether 0 means off (ZeroOff) or get a Min", d.Key)
		}
	}
	want := []string{KeyAuthSessionIdleHours, KeyEditModeIdleTimeoutMinutes}
	if len(got) != len(want) {
		t.Fatalf("ZeroOff settings = %v, want %v", got, want)
	}
	for _, k := range want {
		found := false
		for _, g := range got {
			found = found || g == k
		}
		if !found {
			t.Errorf("%s should be ZeroOff", k)
		}
	}
}

// "Listen on": every network connection (the default) or this computer
// only; it applies after a restart, like the port beside it.
func TestListenOnSetting(t *testing.T) {
	def, ok := defByKey[KeyServerListen]
	if !ok {
		t.Fatal("server.listen has no definition")
	}
	if def.Type != "enum" || def.Default != ListenAll || !def.RestartRequired || strings.Join(def.Enum, ",") != "all,local" {
		t.Fatalf("definition = %+v", def)
	}
	if ListenHost(ListenAll) != "" || ListenHost(ListenLocal) != "127.0.0.1" || ListenHost("junk") != "" {
		t.Fatal("ListenHost: all → every interface, local → 127.0.0.1")
	}
	s := newTestService(t)
	if s.Get(KeyServerListen) != ListenAll {
		t.Fatalf("fresh install: %q", s.Get(KeyServerListen))
	}
	if err := s.Set(KeyServerListen, "0.0.0.0"); err == nil {
		t.Fatal("an address was accepted: only the two choices are")
	}
	if err := s.Set(KeyServerListen, ListenLocal); err != nil || s.Get(KeyServerListen) != ListenLocal {
		t.Fatalf("Set local: %v", err)
	}
}

// A stored key no definition knows (a leftover from some other build) is ignored: not listed, no error.
func TestUnknownStoredKeyIsIgnored(t *testing.T) {
	s, _ := newServiceWithRows(t, map[string]string{"made.up_key": "x"})
	if _, ok := s.All()["made.up_key"]; ok {
		t.Fatal("an unknown stored key is listed")
	}
}

// Task 72 (plain words 4.1, guard 4): a refused value says what to do in
// plain words, never the setting's key ("backup.count") or Go error text.
func TestValidateErrorsNameNoKeys(t *testing.T) {
	s := newTestService(t)
	key := regexp.MustCompile(`\b[a-z]+\.[a-z_]+\b`)
	bad := []string{"abc", "-5", "99999999999", "maybe", `["not-a-cidr"]`, "{", "x"}
	for _, d := range Definitions {
		for _, v := range bad {
			err := s.Validate(d.Key, v)
			if err == nil {
				continue
			}
			// "example.com" is the example a domain's refusal gives (Task 138), never a key.
			if key.MatchString(strings.ReplaceAll(err.Error(), "example.com", "")) || strings.Contains(err.Error(), "strconv") || strings.Contains(err.Error(), "invalid character") {
				t.Errorf("%s=%q: %q names a key or a Go error", d.Key, v, err.Error())
			}
		}
	}
	if err := s.Validate(KeyAuthSessionIdleHours, "99999"); err == nil || err.Error() != "Use a whole number of hours from 1 to 8,760 (or switch it off)." {
		t.Errorf("ZeroOff range: %v", err)
	}
}

// Task 72 fix round 2: a setting whose minimum is 0 (0 is Off) refuses a
// negative number with the plain range, never stores it.
func TestMinZeroSettingRefusesNegative(t *testing.T) {
	s := newTestService(t)
	want := "Use a whole number of hours from 1 to 8,760 (or switch it off)."
	if err := s.Validate(KeyAuthSessionIdleHours, "-5"); err == nil || err.Error() != want {
		t.Errorf("Validate -5 = %v, want %q", err, want)
	}
	if err := s.Set(KeyAuthSessionIdleHours, "-5"); err == nil || err.Error() != want {
		t.Errorf("Set -5 = %v, want %q", err, want)
	}
	if got := s.Get(KeyAuthSessionIdleHours); got == "-5" {
		t.Errorf("stored %q", got)
	}
	if err := s.Validate(KeyAuthSessionIdleHours, "0"); err != nil {
		t.Errorf("0 (Off) refused: %v", err)
	}
}

// A stored choice this HOPS doesn't offer (a newer HOPS's Date and time style,
// say) is used as the default and reported through Adjustments, the same way
// as a clamped limit, until the admin saves the setting.
func TestUnknownStoredChoiceUsesDefaultAndIsReported(t *testing.T) {
	// Every enum setting, an empty stored value included.
	for key, bad := range map[string]string{KeyServerListen: "everywhere", KeyDisplayAnimations: "sometimes", KeyDisplayDateStyle: ""} {
		s, _ := newServiceWithRows(t, map[string]string{key: bad})
		def, _ := s.Definition(key)
		if got := s.Get(key); got != def.Default {
			t.Errorf("%s: in use %q, want the default %q", key, got, def.Default)
		}
		if got, ok := s.Adjustments()[key]; !ok || got != bad {
			t.Errorf("%s: adjustment = %q (%v), want %q reported", key, got, ok, bad)
		}
		if err := s.Set(key, def.Enum[len(def.Enum)-1]); err != nil {
			t.Fatal(err)
		}
		if _, ok := s.Adjustments()[key]; ok {
			t.Errorf("%s: after a save the adjustment must go", key)
		}
	}
	s, _ := newServiceWithRows(t, map[string]string{KeyDisplayDateStyle: "klingon"})
	if got := s.Get(KeyDisplayDateStyle); got != DateStyleNamed {
		t.Fatalf("in use = %q, want the default %q", got, DateStyleNamed)
	}
	if got := s.Adjustments()[KeyDisplayDateStyle]; got != "klingon" {
		t.Fatalf("adjustment = %q, want the stored value reported", got)
	}
	if err := s.Set(KeyDisplayDateStyle, DateStyleUS); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Adjustments()[KeyDisplayDateStyle]; ok {
		t.Error("after a save the adjustment must go")
	}
}

// Task 128: sending logs to a syslog server is off by default, never on
// without a server, and its fields are checked.
func TestSyslogSettings(t *testing.T) {
	if d := defByKey[KeySyslogProtocol]; strings.Join(d.Enum, ",") != strings.Join([]string{syslogsend.ProtoUDP, syslogsend.ProtoTCP, syslogsend.ProtoTLS}, ",") {
		t.Fatalf("protocol choices %v differ from the sender's", d.Enum)
	}
	s := newTestService(t)
	if s.GetBool(KeySyslogEnabled) || s.Get(KeySyslogServer) != "" || s.GetInt(KeySyslogPort) != 514 ||
		s.Get(KeySyslogProtocol) != "udp" || s.Get(KeySyslogMinLevel) != "info" || s.Get(KeySyslogCertificate) != "" {
		t.Fatalf("defaults: %v", s.All())
	}
	if err := s.Set(KeySyslogEnabled, "true"); err == nil || !strings.Contains(err.Error(), "Type the server's name or address") {
		t.Fatalf("on without a server: %v", err)
	}
	for _, port := range []string{"0", "65536", "-1", "x"} {
		if err := s.Set(KeySyslogPort, port); err == nil {
			t.Errorf("port %q accepted", port)
		}
	}
	for _, bad := range []string{"udp://192.168.1.5", "192.168.1.5:514", " 192.168.1.5", "two words"} {
		if err := s.Set(KeySyslogServer, bad); err == nil {
			t.Errorf("server %q accepted", bad)
		}
	}
	if err := s.Set(KeySyslogProtocol, "TLS"); err == nil {
		t.Error("protocol must be one of the choices exactly")
	}
	if err := s.Set(KeySyslogCertificate, "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"); err == nil ||
		!strings.Contains(err.Error(), "private key") {
		t.Errorf("a private key was accepted: %v", err)
	}
	if err := s.Set(KeySyslogServer, "192.168.1.5"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(KeySyslogEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(KeySyslogServer, ""); err == nil || !strings.Contains(err.Error(), "Turn \"Send logs\" off first") {
		t.Fatalf("server cleared while on: %v", err)
	}
	if err := s.Set(KeySyslogEnabled, "false"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(KeySyslogServer, ""); err != nil {
		t.Fatalf("server cleared while off: %v", err)
	}
}

// Task 162, L3: a stored number, on/off or list that can't be read at all is used as the default
// openly, reported through Adjustments like a clamped limit (the Settings page says so), never
// quietly read as the default by GetInt/GetBool/GetStringList.
func TestUnreadableStoredValueUsesDefaultAndIsReported(t *testing.T) {
	for key, bad := range map[string]string{
		KeyStatusCheckIntervalMinutes: "five",
		KeyUploadMaxBytesImport:       "lots",
		KeyStatusChecksEnabled:        "yes please",
		KeyProxyTrustedCIDRs:          "10.0.0.0/8",
	} {
		s, _ := newServiceWithRows(t, map[string]string{key: bad})
		def, _ := s.Definition(key)
		if got := s.Get(key); got != def.Default {
			t.Errorf("%s: in use %q, want the default %q", key, got, def.Default)
		}
		if got, ok := s.Adjustments()[key]; !ok || got != bad {
			t.Errorf("%s: adjustment = %q (%v), want %q reported", key, got, ok, bad)
		}
	}
	// Readable values are not reported.
	s, _ := newServiceWithRows(t, map[string]string{KeyStatusCheckIntervalMinutes: "7", KeyProxyTrustedCIDRs: `["192.0.2.0/24"]`})
	if len(s.Adjustments()) != 0 {
		t.Errorf("readable values reported: %v", s.Adjustments())
	}
}

// A list that can't be read is an error, never a quiet empty list (R2). Load normally catches a
// damaged stored list first (TestUnreadableStoredValueUsesDefaultAndIsReported); this is the
// reader's own refusal, for any value that still reaches it.
func TestGetStringListUnreadableIsAnError(t *testing.T) {
	s := newTestService(t)
	s.mu.Lock()
	s.cache[KeyProxyTrustedCIDRs] = "10.0.0.0/8"
	s.mu.Unlock()
	if got, err := s.GetStringList(KeyProxyTrustedCIDRs); err == nil || got != nil {
		t.Fatalf("GetStringList of a damaged value = %v, %v; want nil and an error", got, err)
	}
}

// Task 182: the Time zone row has no box and no list: the map under it is the one way to choose. Its explanation
// and its refusal say so, and never name a box, a list or a Pick on the map button that isn't there.
func TestTimeZone_WordsNameTheMap(t *testing.T) {
	s := newTestService(t)
	def, ok := s.Definition(KeyTimeZone)
	if !ok {
		t.Fatal("no Time zone setting")
	}
	err := s.Validate(KeyTimeZone, "Mars/Olympus_Mons")
	if err == nil {
		t.Fatal("an unknown time zone was accepted")
	}
	for what, text := range map[string]string{"explanation": def.Description, "refusal": err.Error()} {
		// Task 185: the map has no city dots any more, and no city is named.
		for _, gone := range []string{"Type part", "type part", "from the list", "Pick on the map", " box", "city", "dot"} {
			if strings.Contains(text, gone) {
				t.Errorf("the %s still says %q: %s", what, gone, text)
			}
		}
		if !strings.Contains(text, "on the map") {
			t.Errorf("the %s doesn't say to choose on the map: %s", what, text)
		}
	}
	if err := s.Validate(KeyTimeZone, "Europe/London"); err != nil {
		t.Errorf("Europe/London refused: %v", err)
	}
}

// A setting that is only what each dashboard starts from says so in its description, in one sentence, the
// same words on each: the page has no other mark for it.
func TestDashboardStartingPointsSayADashboardCanChooseDifferently(t *testing.T) {
	const want = "A dashboard can choose differently in its settings."
	for _, key := range []string{KeyEditModeIdleTimeoutMinutes, KeyFoldersAnimatedBackgrounds, KeyStatusCheckIntervalMinutes, KeyStatusCheckTimeoutSeconds} {
		def, ok := defByKey[key]
		if !ok {
			t.Fatalf("%s: no definition", key)
		}
		if strings.Count(def.Description, want) != 1 {
			t.Errorf("%s: description %q must say %q once", key, def.Description, want)
		}
	}
}

// Moving folder backgrounds says what it does now, from the reader's side: a folder's slideshow moves from picture to
// picture, or stays on its first (owner, 2026-12-08: "i dont recall videos ever been mentioned. drop references to it").
func TestMovingFolderBackgroundsSaysWhatItDoes(t *testing.T) {
	d, ok := Lookup(KeyFoldersAnimatedBackgrounds)
	if !ok {
		t.Fatal("no Moving folder backgrounds setting")
	}
	const want = "Lets a folder's slideshow background move from picture to picture. Untick to show only the first picture of " +
		"each folder slideshow, which is kinder to slow devices. A dashboard can choose differently in its settings."
	if d.Description != want {
		t.Errorf("got  %q\nwant %q", d.Description, want)
	}
}

// The settings texts of 2026-12-09, word for word as the owner approved them ("yes" / "ok" / "yes please use"): Stay
// signed in for and Sign out when unused for ("do these 2 options contradict each other?"), Leave edit mode after
// ("what about unsaved changes?"), Largest backup you can upload, and Number of backups kept ("confusing").
func TestSettingsTextsOf20261209(t *testing.T) {
	want := map[string]string{
		KeyAuthSessionLifetimeHours: "The longest you stay signed in on a browser before HOPS asks for your password again, however much " +
			"you use it. Applies the next time you sign in; browsers already signed in keep the time they had. Sign out on a " +
			"browser to end it sooner.",
		KeyAuthSessionIdleHours: "Ticked: a browser that hasn't saved, deleted or started anything for this long is signed out sooner. " +
			"Just looking at pages, and status dots updating, don't count. Unticked: only Stay signed in for applies.",
		KeyUploadMaxBytesBackup: "The biggest backup file that Add a backup from a file (Settings › Backups) accepts. Backups with " +
			"icons and backgrounds are often over 50 MB. If one of yours is refused as too big, raise this.",
		KeyEditModeIdleTimeoutMinutes: "If you're editing a dashboard and don't use the page (mouse, keyboard or touch) for this long, " +
			"HOPS leaves edit mode, so nothing gets changed by accident later. Unsaved changes are never thrown away: HOPS asks " +
			"whether to save them, discard them or keep editing. You stay signed in. Unticked: you stay in edit mode until you " +
			"leave it. A dashboard can choose differently in its settings.",
		KeyBackupCount: "How many backups HOPS keeps, not counting pinned ones. Pin a backup on Settings › Backups to keep it " +
			"until you delete it. When there are more, HOPS deletes the oldest unpinned ones after each new backup and once a " +
			"day, or when you click Clean up now on Settings › Backups.",
	}
	for _, d := range Definitions {
		if w, ok := want[d.Key]; ok {
			if d.Description != w {
				t.Errorf("%s:\n got %q\nwant %q", d.Key, d.Description, w)
			}
			delete(want, d.Key)
		}
	}
	if len(want) != 0 {
		t.Errorf("settings not found: %v", want)
	}
}
