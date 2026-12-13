package store

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Phase 1.5 (design §2.7): settings in one typed row. Empty means "the default" (one spelling only); a
// value means the admin chose it, even if it equals the default; Reset empties it. Every test runs on
// one connection, as HOPS keeps it (openTest).

func readAll(t *testing.T, db *sql.DB) *Settings {
	t.Helper()
	s, err := ReadSettings(bg, db)
	if err != nil {
		t.Fatalf("ReadSettings: %v", err)
	}
	return s
}

func mustGet(t *testing.T, s *Settings, key string) SettingValue {
	t.Helper()
	v, ok := s.Get(key)
	if !ok {
		t.Fatalf("no setting %s", key)
	}
	return v
}

// stored is the raw column: nil when empty.
func storedSetting(t *testing.T, db *sql.DB, col string) any {
	t.Helper()
	var v any
	if err := db.QueryRow("SELECT " + col + " FROM settings WHERE id = 1").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func asPlain(t *testing.T, err error) (plain string, refused bool) {
	t.Helper()
	var r *Refused
	if errors.As(err, &r) {
		return r.Plain(), true
	}
	var f *Failure
	if errors.As(err, &f) {
		return f.Plain(), false
	}
	t.Fatalf("not a Refused or a Failure: %T %v", err, err)
	return "", false
}

func TestSettingsEmptyRowGivesEveryDefault(t *testing.T) {
	db := created(t)
	s := readAll(t, db)
	n := 0
	for _, d := range settings.Definitions {
		if _, ok := settingColumns[d.Key]; !ok {
			if _, ok := s.Get(d.Key); ok {
				t.Errorf("%s has no column but is read as one", d.Key)
			}
			continue
		}
		n++
		v := mustGet(t, s, d.Key)
		if v.Value != d.Default || v.Default != d.Default || v.Chosen || v.Unusable != "" {
			t.Errorf("%s on an empty row: %+v, want the default %q, not chosen", d.Key, v, d.Default)
		}
		if v.RestartRequired != d.RestartRequired {
			t.Errorf("%s: restart needed %v, the definition says %v (R25)", d.Key, v.RestartRequired, d.RestartRequired)
		}
	}
	if n != 34 || len(s.All()) != 34 {
		t.Errorf("read %d settings (%d listed), want the 34 with a column", n, len(s.All()))
	}
	// In definition order, so a page lists them as the definitions do.
	var keys []string
	for _, v := range s.All() {
		keys = append(keys, v.Key)
	}
	var want []string
	for _, d := range settings.Definitions {
		if _, ok := settingColumns[d.Key]; ok {
			want = append(want, d.Key)
		}
	}
	if !slices.Equal(keys, want) {
		t.Errorf("order %v, want %v", keys, want)
	}
	if s.SyslogOn() {
		t.Error("syslog is On with no server")
	}
	if s.Int(settings.KeyServerPort) != 8080 || !s.Bool(settings.KeyStatusChecksEnabled) {
		t.Errorf("typed reads of the defaults: port %d, checks %v", s.Int(settings.KeyServerPort), s.Bool(settings.KeyStatusChecksEnabled))
	}
	if l, err := TrustedProxies(bg, db); err != nil || len(l) != 0 {
		t.Errorf("trusted proxies on an empty install: %v %v", l, err)
	}
	if l, err := SyslogCertificates(bg, db); err != nil || len(l) != 0 {
		t.Errorf("certificates on an empty install: %v %v", l, err)
	}
	if a, err := HelpersAddress(bg, db); err != nil || a != "" {
		t.Errorf("helpers address on an empty install: %q %v", a, err)
	}
}

func TestSettingEqualToTheDefaultStaysChosen(t *testing.T) {
	db := created(t)
	if err := SetSetting(bg, db, settings.KeyBackupCount, "100"); err != nil {
		t.Fatal(err)
	}
	if got := storedSetting(t, db, "backup_count"); got != int64(100) {
		t.Fatalf("backup_count stored %#v, want 100 (chosen, even though it is the default)", got)
	}
	v := mustGet(t, readAll(t, db), settings.KeyBackupCount)
	if !v.Chosen || v.Value != "100" || v.Default != "100" {
		t.Errorf("%+v, want chosen 100 with default 100", v)
	}
}

func TestSettingsAreStoredTyped(t *testing.T) {
	db := created(t)
	for k, v := range map[string]string{
		settings.KeyStatusChecksEnabled: "false",
		settings.KeyServerPort:          "8123",
		settings.KeyLogLevel:            "warn",
		settings.KeyServerListen:        settings.ListenLocal,
	} {
		if err := SetSetting(bg, db, k, v); err != nil {
			t.Fatalf("%s %s: %v", k, v, err)
		}
	}
	var checks, port any
	var level, listen string
	if err := db.QueryRow(`SELECT status_checks_enabled, server_port, log_level, server_listen FROM settings`).
		Scan(&checks, &port, &level, &listen); err != nil {
		t.Fatal(err)
	}
	if checks != int64(0) || port != int64(8123) || level != "warn" || listen != "local" {
		t.Errorf("stored %#v %#v %q %q", checks, port, level, listen)
	}
	s := readAll(t, db)
	if s.Bool(settings.KeyStatusChecksEnabled) || s.Int(settings.KeyServerPort) != 8123 ||
		mustGet(t, s, settings.KeyStatusChecksEnabled).Value != "false" {
		t.Errorf("read back wrong: %+v", s.All())
	}
}

func TestSettingRefusalsInPlainWordsChangeNothing(t *testing.T) {
	db := created(t)
	if err := SetSetting(bg, db, settings.KeyServerPort, "8123"); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ key, value, words string }{
		{settings.KeyServerPort, "abc", "Use a whole number from 1 to 65535."},
		{settings.KeyServerPort, "0", "Use a whole number from 1 to 65535."},
		{settings.KeyBackupCount, "2", "Use a whole number from 3 to 1,000."},
		{settings.KeyServerListen, "everywhere", "Choose one of the options in the list."},
		{settings.KeyStatusChecksEnabled, "1", "Choose On or Off."},
		{settings.KeyTimeZone, "Nowhere/Atlantis", "HOPS doesn't know that time zone."},
		{settings.KeySyslogServer, "http://192.0.2.5/", "Type only the server's name or address"},
	}
	for _, c := range cases {
		err := SetSetting(bg, db, c.key, c.value)
		if err == nil {
			t.Errorf("%s %q was taken", c.key, c.value)
			continue
		}
		plain, refused := asPlain(t, err)
		if !refused || !strings.HasPrefix(plain, c.words) {
			t.Errorf("%s %q: %q (refused %v), want %q", c.key, c.value, plain, refused, c.words)
		}
		if strings.Contains(plain, "settings.") || strings.Contains(plain, c.key) {
			t.Errorf("%s: the refusal shows a column or key: %q", c.key, plain)
		}
	}
	if got := storedSetting(t, db, "server_port"); got != int64(8123) {
		t.Errorf("a refused value changed the row: %#v", got)
	}
	// The database refuses a value of the wrong type by itself (STRICT), and one out of range (CHECK).
	if _, err := db.Exec(`UPDATE settings SET server_port = 'abc'`); err == nil ||
		!strings.Contains(err.Error(), "cannot store TEXT value in INTEGER column settings.server_port") {
		t.Errorf("the database took text in the port column: %v", err)
	}
	if _, err := db.Exec(`UPDATE settings SET status_checks_enabled = 2`); err == nil {
		t.Error("the database took 2 for a yes/no setting")
	}
}

func TestSettingFaultsAreFailuresNotRefusals(t *testing.T) {
	db := created(t)
	for _, key := range []string{"no.such.setting", settings.KeyProxyTrustedCIDRs, settings.KeySyslogCertificate} {
		err := SetSetting(bg, db, key, "x")
		if err == nil {
			t.Errorf("%s was saved", key)
			continue
		}
		if plain, refused := asPlain(t, err); refused || !strings.Contains(plain, "fault in HOPS") {
			t.Errorf("%s: %q (refused %v), want a Failure saying it is HOPS's fault", key, plain, refused)
		}
		if err := ResetSetting(bg, db, key); err == nil {
			t.Errorf("%s was reset", key)
		}
	}
}

func TestResetEmptiesTheColumn(t *testing.T) {
	db := created(t)
	if err := SetSetting(bg, db, settings.KeyBackupCount, "250"); err != nil {
		t.Fatal(err)
	}
	if err := ResetSetting(bg, db, settings.KeyBackupCount); err != nil {
		t.Fatal(err)
	}
	if got := storedSetting(t, db, "backup_count"); got != nil {
		t.Errorf("after Reset backup_count is %#v, want empty", got)
	}
	v := mustGet(t, readAll(t, db), settings.KeyBackupCount)
	if v.Chosen || v.Value != "100" {
		t.Errorf("after Reset: %+v, want the default 100, not chosen", v)
	}
	// Resetting what was never chosen is fine and changes nothing.
	if err := ResetSetting(bg, db, settings.KeyLogLevel); err != nil {
		t.Error(err)
	}
}

func TestEmptyTextIsTheDefaultOneSpelling(t *testing.T) {
	db := created(t)
	if err := SetSetting(bg, db, settings.KeyDiscoveryDomain, " Example.COM. "); err != nil {
		t.Fatal(err)
	}
	if got := storedSetting(t, db, "discovery_domain"); got != "example.com" {
		t.Errorf("domain stored %#v, want it as Set keeps it, example.com", got)
	}
	for _, k := range []string{settings.KeyDiscoveryDomain, settings.KeySyslogServer, settings.KeyTimeZone} {
		if err := SetSetting(bg, db, k, ""); err != nil {
			t.Fatalf("%s empty: %v", k, err)
		}
		col := settingColumns[k]
		if got := storedSetting(t, db, col); got != nil {
			t.Errorf("%s: an empty text stored as %#v, want empty (the one spelling)", k, got)
		}
	}
}

func TestALaterDefaultReachesOnlyWhatWasNotChosen(t *testing.T) {
	db := created(t)
	if err := SetSetting(bg, db, settings.KeyLogLevel, "info"); err != nil { // chosen, equal to today's default
		t.Fatal(err)
	}
	later := append([]settings.Definition(nil), settings.Definitions...)
	for i := range later {
		switch later[i].Key {
		case settings.KeyBackupCount:
			later[i].Default = "200"
		case settings.KeyLogLevel:
			later[i].Default = "warn"
		}
	}
	s, err := readSettingsFrom(bg, db, later)
	if err != nil {
		t.Fatal(err)
	}
	if v := mustGet(t, s, settings.KeyBackupCount); v.Value != "200" || v.Chosen {
		t.Errorf("an unchosen setting didn't follow the later default: %+v", v)
	}
	if v := mustGet(t, s, settings.KeyLogLevel); v.Value != "info" || !v.Chosen || v.Default != "warn" {
		t.Errorf("a chosen setting followed the later default: %+v", v)
	}
}

func TestSyslogIsOnExactlyWhenAServerIsSet(t *testing.T) {
	// Decision 4: no separate switch; clearing the server turns sending off, and nothing is kept for it.
	db := created(t)
	if err := SetSetting(bg, db, settings.KeySyslogServer, "192.0.2.5"); err != nil {
		t.Fatal(err)
	}
	if !readAll(t, db).SyslogOn() {
		t.Error("a server is set but syslog is Off")
	}
	if err := ResetSetting(bg, db, settings.KeySyslogServer); err != nil {
		t.Fatal(err)
	}
	if readAll(t, db).SyslogOn() {
		t.Error("the server is cleared but syslog is On")
	}
	err := SetSetting(bg, db, settings.KeySyslogEnabled, "true")
	if err == nil {
		t.Fatal("syslog.enabled was stored")
	}
	if plain, refused := asPlain(t, err); !refused || !strings.Contains(plain, "server") {
		t.Errorf("syslog's switch: %q (refused %v), want words pointing at the server", plain, refused)
	}
}

func TestAStoredValueHOPSCanNotUseIsSaid(t *testing.T) {
	// A value the database holds but this HOPS can't use (a time zone this computer doesn't know, a
	// hand-edited server): the default is used, and said; never quietly.
	db := created(t)
	if _, err := db.Exec(`UPDATE settings SET time_zone = 'Nowhere/Atlantis', syslog_server = 'http://x/'`); err != nil {
		t.Fatal(err)
	}
	s := readAll(t, db)
	for _, k := range []string{settings.KeyTimeZone, settings.KeySyslogServer} {
		v := mustGet(t, s, k)
		if v.Value != "" || !v.Chosen || v.Unusable == "" || v.Stored == "" {
			t.Errorf("%s: %+v, want the default used, chosen, the stored value kept and why said", k, v)
		}
	}
	if s.SyslogOn() {
		t.Error("syslog is On with a server HOPS can't use")
	}
	if len(s.Unusable()) != 2 {
		t.Errorf("unusable settings listed: %v, want 2", s.Unusable())
	}
}

func TestSettingsReadFailuresAreSaid(t *testing.T) {
	db := created(t)
	if _, err := db.Exec(`DELETE FROM settings`); err != nil {
		t.Fatal(err)
	}
	_, err := ReadSettings(bg, db)
	if err == nil {
		t.Fatal("a missing settings row read as every default")
	}
	if plain, _ := asPlain(t, err); !strings.Contains(plain, "settings") {
		t.Errorf("missing row: %q", plain)
	}
	if err := SetSetting(bg, db, settings.KeyBackupCount, "50"); err == nil {
		t.Error("a setting was saved with no settings row")
	}
	_ = db.Close()
	if _, err := ReadSettings(bg, db); err == nil {
		t.Error("a closed database read as settings")
	} else {
		asPlain(t, err)
	}
}

func TestTrustedProxiesList(t *testing.T) {
	db := created(t)
	if err := SetTrustedProxies(bg, db, []string{"192.0.2.0/24", "198.51.100.7/32"}); err != nil {
		t.Fatal(err)
	}
	got, err := TrustedProxies(bg, db)
	if err != nil || !slices.Equal(got, []string{"192.0.2.0/24", "198.51.100.7/32"}) {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range [][]string{{"198.51.100.7"}, {"192.0.2.0/24", "192.0.2.0/24"}} {
		err := SetTrustedProxies(bg, db, bad)
		if err == nil {
			t.Errorf("%v was taken", bad)
			continue
		}
		if plain, refused := asPlain(t, err); !refused || plain == "" {
			t.Errorf("%v: %q, want a plain refusal", bad, plain)
		}
	}
	if got, _ := TrustedProxies(bg, db); len(got) != 2 {
		t.Errorf("a refused list changed the list: %v", got)
	}
	if err := SetTrustedProxies(bg, db, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := TrustedProxies(bg, db); len(got) != 0 {
		t.Errorf("an empty list kept %v", got)
	}
}

func TestAListWriteThatFailsPartwayChangesNothing(t *testing.T) {
	db := created(t)
	if err := SetTrustedProxies(bg, db, []string{"192.0.2.0/24"}); err != nil {
		t.Fatal(err)
	}
	pems := testCerts(t, 2)
	if err := SetSetting(bg, db, settings.KeySyslogServer, "192.0.2.5"); err != nil {
		t.Fatal(err)
	}
	if err := SetSyslogCertificates(bg, db, pems[0]); err != nil {
		t.Fatal(err)
	}
	// Forced failures: the second row of each new list is refused by the database itself.
	for _, q := range []string{
		`CREATE TRIGGER fail_proxy BEFORE INSERT ON trusted_proxies WHEN NEW.cidr = '198.51.100.0/24'
		 BEGIN SELECT RAISE(ABORT, 'forced'); END`,
		`CREATE TRIGGER fail_cert BEFORE INSERT ON syslog_certificates WHEN NEW.position = 1
		 BEGIN SELECT RAISE(ABORT, 'forced'); END`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	err := SetTrustedProxies(bg, db, []string{"203.0.113.0/24", "198.51.100.0/24"})
	if err == nil {
		t.Fatal("the forced failure was not returned")
	}
	if _, refused := asPlain(t, err); refused {
		t.Error("a database failure was called the admin's mistake")
	}
	if got, _ := TrustedProxies(bg, db); !slices.Equal(got, []string{"192.0.2.0/24"}) {
		t.Errorf("a failed write left %v, want the old list", got)
	}
	if err := SetSyslogCertificates(bg, db, pems[0]+pems[1]); err == nil {
		t.Fatal("the forced certificate failure was not returned")
	}
	if got, _ := SyslogCertificates(bg, db); len(got) != 1 || got[0] != pems[0] {
		t.Errorf("a failed write left %d certificates, want the old one", len(got))
	}
}

func TestSyslogCertificatesOneRowEach(t *testing.T) {
	db := created(t)
	pems := testCerts(t, 2)
	if err := SetSetting(bg, db, settings.KeySyslogServer, "192.0.2.5"); err != nil {
		t.Fatal(err)
	}
	if err := SetSyslogCertificates(bg, db, "\n"+pems[0]+"\n"+pems[1]); err != nil {
		t.Fatal(err)
	}
	got, err := SyslogCertificates(bg, db)
	if err != nil || len(got) != 2 || got[0] != pems[0] || got[1] != pems[1] {
		t.Fatalf("got %d certificates (%v), want the two in the order pasted", len(got), err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM syslog_certificates`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("%d rows, want one per certificate (%v)", n, err)
	}
	key := "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"
	err = SetSyslogCertificates(bg, db, key)
	if plain, refused := asPlain(t, err); !refused || !strings.Contains(plain, "private key") {
		t.Errorf("a private key: %q (refused %v)", plain, refused)
	}
	if got, _ := SyslogCertificates(bg, db); len(got) != 2 {
		t.Errorf("a refused paste changed the list: %d", len(got))
	}
	if err := SetSyslogCertificates(bg, db, "  "); err != nil {
		t.Fatal(err)
	}
	if got, _ := SyslogCertificates(bg, db); len(got) != 0 {
		t.Errorf("an empty paste kept %d", len(got))
	}
}

func TestHelpersAddressThroughTheService(t *testing.T) {
	db := created(t)
	if _, err := SetHelpersAddress(bg, db, "http://hops.example.lan:8080"); err != nil {
		t.Fatal(err)
	}
	if a, err := HelpersAddress(bg, db); err != nil || a != "http://hops.example.lan:8080" {
		t.Fatalf("%q %v", a, err)
	}
	if _, err := SetHelpersAddress(bg, db, ""); err != nil {
		t.Fatal(err)
	}
	if got := storedSetting(t, db, "helpers_address"); got != nil {
		t.Errorf("no address stored as %#v, want empty", got)
	}
	// The helpers address isn't one of the definitions' settings, so the settings list never holds it.
	if _, ok := readAll(t, db).Get("helpers.address"); ok {
		t.Error("the helpers address is listed as a setting")
	}
}

// The address check is the service's own (phase 3.8 a1): empty or blank is none; spaces around it and a
// trailing slash go; anything but http(s)://host[:port][/path] is refused with the helpers page's words, and a
// refusal stores nothing.
func TestHelpersAddressIsCheckedByTheService(t *testing.T) {
	db := created(t)
	for in, want := range map[string]string{
		"  https://hops.example.lan/hops/  ": "https://hops.example.lan/hops",
		"http://hops.example.lan:8080/":      "http://hops.example.lan:8080",
		"http://192.0.2.5:8080":              "http://192.0.2.5:8080",
	} {
		got, err := SetHelpersAddress(bg, db, in)
		if err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
		if a, err := HelpersAddress(bg, db); err != nil || a != want {
			t.Errorf("%q read back as %q %v", in, a, err)
		}
	}
	for _, blank := range []string{"", "   "} {
		if got, err := SetHelpersAddress(bg, db, blank); err != nil || got != "" {
			t.Errorf("%q: %q %v", blank, got, err)
		}
		if v := storedSetting(t, db, "helpers_address"); v != nil {
			t.Errorf("%q stored as %#v, want empty", blank, v)
		}
	}
	const kept = "http://hops.example.lan:8080"
	if _, err := SetHelpersAddress(bg, db, kept); err != nil {
		t.Fatal(err)
	}
	long := "http://hops.example.lan/"
	long += strings.Repeat("a", 513-len(long))
	for name, bad := range map[string]string{
		"no scheme": "hops.example.lan", "ftp": "ftp://hops.example.lan", "no host": "http://", "port only": "http://:8080",
		"user info": "http://jo:pw@hops.example.lan", "query": "http://hops.example.lan/?a=1", "empty query": "http://hops.example.lan/?",
		"fragment": "http://hops.example.lan/#x", "empty fragment": "http://hops.example.lan/#", "space": "http://hops.example.lan/a b",
		"tab": "http://hops.example.lan/a\tb", "javascript": "javascript:alert(1)", "over 512": long,
	} {
		got, err := SetHelpersAddress(bg, db, bad)
		var r *Refused
		if !errors.As(err, &r) || r.Plain() != HelpersAddressBadWords || got != "" {
			t.Errorf("%s (%q): %q %v", name, bad, got, err)
		}
		if a, err := HelpersAddress(bg, db); err != nil || a != kept {
			t.Errorf("%s: a refusal changed the address to %q %v", name, a, err)
		}
	}
	if HelpersAddressBadWords != "The HOPS address for helpers must be a full http:// or https:// address, like "+
		"http://hops.example.lan:8080, with nothing after the address but an optional path." {
		t.Errorf("the words changed: %q", HelpersAddressBadWords)
	}
	// 512 characters is still allowed.
	if got, err := SetHelpersAddress(bg, db, long[:512]); err != nil || got != long[:512] {
		t.Errorf("512 characters: %q %v", got, err)
	}
}

func TestTheSafeModeCopyIsWrittenFromTheRow(t *testing.T) {
	db := created(t)
	dir := t.TempDir()
	if err := WriteSafeModeCopy(bg, db, dir); err != nil {
		t.Fatal(err)
	}
	if p, l, ok := safemode.LastAddr(dir); !ok || p != 8080 || l != settings.ListenAll {
		t.Errorf("empty row: copy says %d %q %v, want the defaults 8080 all", p, l, ok)
	}
	if err := SetSetting(bg, db, settings.KeyServerPort, "8123"); err != nil {
		t.Fatal(err)
	}
	if err := SetSetting(bg, db, settings.KeyServerListen, settings.ListenLocal); err != nil {
		t.Fatal(err)
	}
	if err := WriteSafeModeCopy(bg, db, dir); err != nil {
		t.Fatal(err)
	}
	if p, l, ok := safemode.LastAddr(dir); !ok || p != 8123 || l != settings.ListenLocal {
		t.Errorf("copy says %d %q %v, want 8123 local", p, l, ok)
	}
	// The copy is never read as a setting: changing it changes nothing in the row.
	if err := os.WriteFile(filepath.Join(dir, safemode.LastPortFile), []byte("9999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readAll(t, db).Int(settings.KeyServerPort); got != 8123 {
		t.Errorf("the copy was read as the setting: %d", got)
	}
	// Writing it fails: said, as a Failure the start-up shows, never quiet.
	err := WriteSafeModeCopy(bg, db, filepath.Join(dir, "not-there"))
	if err == nil {
		t.Fatal("a copy that couldn't be written was not said")
	}
	var f *Failure
	if !errors.As(err, &f) || !strings.Contains(f.Plain(), "recovery page") || f.Detail() == "" {
		t.Errorf("got %T %v, want a Failure naming the recovery page, with detail", err, err)
	}
	// HOPS's one data-folder sentence (tenet 12; schema batch leftovers), never a wording of its own.
	if f != nil && !strings.Contains(f.Plain(), plainerr.DataFolderCheckSentence+", then restart HOPS from Settings › Global settings") {
		t.Errorf("%q doesn't say the one data-folder sentence", f.Plain())
	}
}

// testCerts makes n self-signed certificates, each as PEM text.
func testCerts(t *testing.T, n int) []string {
	t.Helper()
	var out []string
	for i := 0; i < n; i++ {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(int64(i + 1)),
			Subject:      pkix.Name{CommonName: "syslog.example.lan"},
			NotBefore:    time.Unix(0, 0),
			NotAfter:     time.Unix(0, 0).Add(time.Hour),
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})))
	}
	return out
}

func TestATypedReadOfAKeyWithNoColumnIsLoud(t *testing.T) {
	s := readAll(t, created(t))
	for _, key := range []string{"no.such.setting", settings.KeyProxyTrustedCIDRs, settings.KeySyslogEnabled} {
		for name, read := range map[string]func(){
			"Int":  func() { s.Int(key) },
			"Bool": func() { s.Bool(key) },
		} {
			func() {
				defer func() {
					if recover() == nil {
						t.Errorf("%s(%s) quietly gave a value", name, key)
					}
				}()
				read()
			}()
		}
	}
}

// Owner, 2026-11-28: "Cleared with the server (Recommended)": "clearing the server clears the rest;
// turning syslog on again starts from the defaults". And nothing of syslog's is set without a server.
func TestClearingTheSyslogServerClearsTheRest(t *testing.T) {
	for _, clear := range []struct {
		name string
		do   func(db *sql.DB) error
	}{
		{"set empty", func(db *sql.DB) error { return SetSetting(bg, db, settings.KeySyslogServer, "") }},
		{"Reset", func(db *sql.DB) error { return ResetSetting(bg, db, settings.KeySyslogServer) }},
	} {
		db := created(t)
		if err := SetSetting(bg, db, settings.KeySyslogServer, "192.0.2.5"); err != nil {
			t.Fatal(err)
		}
		for k, v := range map[string]string{settings.KeySyslogPort: "6514", settings.KeySyslogProtocol: "tls",
			settings.KeySyslogMinLevel: "warn"} {
			if err := SetSetting(bg, db, k, v); err != nil {
				t.Fatalf("%s: %v", k, err)
			}
		}
		if err := SetSyslogCertificates(bg, db, testCerts(t, 1)[0]); err != nil {
			t.Fatal(err)
		}
		if err := clear.do(db); err != nil {
			t.Fatalf("%s: %v", clear.name, err)
		}
		s := readAll(t, db)
		for _, k := range []string{settings.KeySyslogServer, settings.KeySyslogPort, settings.KeySyslogProtocol, settings.KeySyslogMinLevel} {
			if v := mustGet(t, s, k); v.Chosen {
				t.Errorf("%s: after clearing the server %s is still chosen: %+v", clear.name, k, v)
			}
		}
		if got, _ := SyslogCertificates(bg, db); len(got) != 0 {
			t.Errorf("%s: after clearing the server %d certificates are kept", clear.name, len(got))
		}
	}
}

func TestSyslogSettingsNeedTheServerFirst(t *testing.T) {
	db := created(t)
	for k, v := range map[string]string{settings.KeySyslogPort: "6514", settings.KeySyslogProtocol: "tcp",
		settings.KeySyslogMinLevel: "warn"} {
		err := SetSetting(bg, db, k, v)
		if err == nil {
			t.Errorf("%s was saved with no syslog server", k)
			continue
		}
		if plain, refused := asPlain(t, err); !refused || !strings.Contains(plain, "Save a syslog server first") {
			t.Errorf("%s: %q (refused %v)", k, plain, refused)
		}
		if got := storedSetting(t, db, settingColumns[k]); got != nil {
			t.Errorf("%s stored %#v", k, got)
		}
	}
	err := SetSyslogCertificates(bg, db, testCerts(t, 1)[0])
	if plain, refused := asPlain(t, err); !refused || !strings.Contains(plain, "Save a syslog server first") {
		t.Errorf("a certificate with no server: %q (refused %v)", plain, refused)
	}
	// Clearing what is already empty is not refused.
	if err := SetSyslogCertificates(bg, db, ""); err != nil {
		t.Errorf("clearing the certificates with no server: %v", err)
	}
	if err := ResetSetting(bg, db, settings.KeySyslogPort); err != nil {
		t.Errorf("resetting the port with no server: %v", err)
	}
}

// Review 1, finding 1: a value the setting's own check accepts is one its column holds, so it is saved,
// never turned into a "try again" failure. One sample of each kind, every choice in both cases.
func TestEveryValueTheCheckAcceptsIsSaved(t *testing.T) {
	db := created(t)
	if err := SetSetting(bg, db, settings.KeySyslogServer, "192.0.2.5"); err != nil { // syslog's need a server
		t.Fatal(err)
	}
	n := 0
	for _, d := range settings.Definitions {
		_, ok := settingColumns[d.Key]
		if !ok || d.Key == settings.KeySyslogServer {
			continue
		}
		var samples []string
		switch d.Type {
		case "int", "duration_seconds", "duration_minutes", "duration_hours", "bytes":
			samples = []string{strconv.Itoa(d.Min), strconv.Itoa(d.Max), d.Default}
		case "bool":
			samples = []string{"true", "false"}
		case "enum", "log_level":
			for _, e := range d.Enum {
				samples = append(samples, e, strings.ToUpper(e))
			}
		case "host", "domain", "time_zone":
			samples = []string{"", "Example.COM", "example.com", "Europe/London", "192.0.2.5"}
		default:
			t.Errorf("%s: a type (%s) this test doesn't know", d.Key, d.Type)
		}
		for _, v := range samples {
			want, err := settings.CheckValue(d.Key, v)
			if err != nil {
				continue // refused by the check: TestSettingRefusalsInPlainWordsChangeNothing
			}
			n++
			if err := SetSetting(bg, db, d.Key, v); err != nil {
				t.Errorf("%s %q: the check accepts it but saving it failed: %v", d.Key, v, err)
				continue
			}
			got, _ := readAll(t, db).Get(d.Key)
			if d.Type == "log_level" {
				want = strings.ToLower(want)
			}
			if got.Value != want || got.Unusable != "" {
				t.Errorf("%s %q: read back %+v, want %q", d.Key, v, got, want)
			}
		}
	}
	if n < 60 {
		t.Errorf("only %d accepted samples tried", n)
	}
}

// Review 1, finding 2: clearing the server is all or nothing.
func TestClearingTheSyslogServerFailingPartwayChangesNothing(t *testing.T) {
	db := created(t)
	if err := SetSetting(bg, db, settings.KeySyslogServer, "192.0.2.5"); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{settings.KeySyslogPort: "6514", settings.KeySyslogProtocol: "tls",
		settings.KeySyslogMinLevel: "warn"} {
		if err := SetSetting(bg, db, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetSyslogCertificates(bg, db, testCerts(t, 1)[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER fail_clear BEFORE DELETE ON syslog_certificates
		BEGIN SELECT RAISE(ABORT, 'forced'); END`); err != nil {
		t.Fatal(err)
	}
	for _, clear := range []func() error{
		func() error { return SetSetting(bg, db, settings.KeySyslogServer, "") },
		func() error { return ResetSetting(bg, db, settings.KeySyslogServer) },
	} {
		err := clear()
		if err == nil {
			t.Fatal("the forced failure was not returned")
		}
		if _, refused := asPlain(t, err); refused {
			t.Error("a database failure was called the admin's mistake")
		}
		s := readAll(t, db)
		for k, want := range map[string]string{settings.KeySyslogServer: "192.0.2.5", settings.KeySyslogPort: "6514",
			settings.KeySyslogProtocol: "tls", settings.KeySyslogMinLevel: "warn"} {
			if v := mustGet(t, s, k); v.Value != want || !v.Chosen {
				t.Errorf("%s after a failed clear: %+v, want %q kept", k, v, want)
			}
		}
		if got, _ := SyslogCertificates(bg, db); len(got) != 1 {
			t.Errorf("a failed clear left %d certificates, want 1", len(got))
		}
	}
}

// Review 1, findings 3 and 4: the list comes back in address order, and the same network written two
// ways is one network.
func TestTrustedProxiesOrderAndSameNetwork(t *testing.T) {
	db := created(t)
	if err := SetTrustedProxies(bg, db, []string{"2001:db8::/32", "192.0.2.10/32", "198.51.100.0/24", "192.0.2.9/32"}); err != nil {
		t.Fatal(err)
	}
	got, err := TrustedProxies(bg, db)
	want := []string{"192.0.2.9/32", "192.0.2.10/32", "198.51.100.0/24", "2001:db8::/32"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("order %v (%v), want %v", got, err, want)
	}
	for _, twice := range [][]string{{"2001:DB8::/32", "2001:db8::/32"}, {"192.0.2.0/24", "192.0.2.5/24"}} {
		err := SetTrustedProxies(bg, db, twice)
		plain, refused := "", false
		if err != nil {
			plain, refused = asPlain(t, err)
		}
		if !refused || !strings.Contains(plain, twice[1]) || !strings.Contains(plain, "twice") {
			t.Errorf("%v: %q (refused %v), want refused as the same network twice, naming %s", twice, plain, refused, twice[1])
		}
	}
	if got, _ := TrustedProxies(bg, db); len(got) != 4 {
		t.Errorf("a refused list changed the list: %v", got)
	}
}

// Review 1, finding 6: every number and yes/no setting with a column reads through Int/Bool, on an
// empty row and on a chosen one, without a panic and at the right value.
func TestEveryNumberAndYesNoReadsTyped(t *testing.T) {
	db := created(t)
	check := func(when string, s *Settings) {
		for _, d := range settings.Definitions {
			if _, ok := settingColumns[d.Key]; !ok {
				continue
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s: %s panicked: %v", when, d.Key, r)
					}
				}()
				switch d.Type {
				case "int", "duration_seconds", "duration_minutes", "duration_hours", "bytes":
					if got := s.Int(d.Key); strconv.Itoa(got) != d.Default {
						t.Errorf("%s: Int(%s) = %d, want %s", when, d.Key, got, d.Default)
					}
				case "bool":
					if got := s.Bool(d.Key); strconv.FormatBool(got) != d.Default {
						t.Errorf("%s: Bool(%s) = %v, want %s", when, d.Key, got, d.Default)
					}
				}
			}()
		}
	}
	check("empty row", readAll(t, db))
	if err := SetSetting(bg, db, settings.KeySyslogServer, "192.0.2.5"); err != nil {
		t.Fatal(err)
	}
	for _, d := range settings.Definitions {
		if _, ok := settingColumns[d.Key]; !ok {
			continue
		}
		switch d.Type {
		case "int", "duration_seconds", "duration_minutes", "duration_hours", "bytes", "bool":
			if err := SetSetting(bg, db, d.Key, d.Default); err != nil {
				t.Fatalf("%s: %v", d.Key, err)
			}
		}
	}
	check("chosen row", readAll(t, db))
}
