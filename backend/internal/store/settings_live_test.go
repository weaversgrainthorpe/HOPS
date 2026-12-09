package store

import (
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Phase 3.5: the live settings service: the one settings row and its two lists, held in memory, with
// change notices, so every reader (background jobs included) sees a save without a restart.

func openLive(t *testing.T) *LiveSettings {
	t.Helper()
	l, err := OpenSettings(bg, created(t))
	if err != nil {
		t.Fatalf("OpenSettings: %v", err)
	}
	return l
}

// LiveSettings is a settings.Reader (the leaf packages take that).
var _ settings.Reader = (*LiveSettings)(nil)

func TestLiveSettings_AnEmptyRowReadsEveryDefault(t *testing.T) {
	l := openLive(t)
	if got := l.Int(settings.KeyBackupCount); got != 100 {
		t.Errorf("backup count = %d, want the default 100", got)
	}
	if got := l.Text(settings.KeyLogLevel); got != "info" {
		t.Errorf("log level = %q, want info", got)
	}
	if !l.Bool(settings.KeyStatusChecksEnabled) {
		t.Error("status checks are off; the default is on")
	}
	if l.SyslogOn() || len(l.TrustedProxies()) != 0 || len(l.SyslogCertificates()) != 0 {
		t.Error("syslog on, or a list not empty, on a new row")
	}
	v, _ := l.Snapshot().Get(settings.KeyBackupCount)
	if v.Chosen {
		t.Error("a setting never changed reads as chosen")
	}
}

func TestLiveSettings_OpenFailsOnAMissingRow(t *testing.T) {
	db := created(t)
	if _, err := db.Exec(`DELETE FROM settings`); err != nil {
		t.Fatal(err)
	}
	l, err := OpenSettings(bg, db)
	if err == nil || l != nil {
		t.Fatalf("OpenSettings on a missing row = %v, %v; want a failure (never every default)", l, err)
	}
	if plain, refused := asPlain(t, err); refused || !strings.Contains(plain, "couldn't read HOPS's settings") {
		t.Errorf("words = %q (refused %v)", plain, refused)
	}
}

func TestLiveSettings_ASaveReachesTheCopyAndTheSubscribers(t *testing.T) {
	l := openLive(t)
	var told []int
	l.Subscribe(settings.KeyBackupCount, func() { told = append(told, l.Int(settings.KeyBackupCount)) })
	other := 0
	l.Subscribe(settings.KeyLogLevel, func() { other++ })

	if warn, err := l.Set(bg, settings.KeyBackupCount, "250"); err != nil || warn != "" {
		t.Fatalf("Set: %q, %v", warn, err)
	}
	if got := l.Int(settings.KeyBackupCount); got != 250 {
		t.Errorf("the copy holds %d after the save, want 250", got)
	}
	if !slices.Equal(told, []int{250}) {
		t.Errorf("the subscriber was told %v, want once, reading 250", told)
	}
	if other != 0 {
		t.Error("another key's subscriber was told")
	}
	// The row holds it too: a second service on the same database reads it.
	if l2, err := OpenSettings(bg, l.db); err != nil || l2.Int(settings.KeyBackupCount) != 250 {
		t.Errorf("a new service reads %v, %v", l2, err)
	}
	// A save that leaves the value as it was tells nobody.
	if _, err := l.Set(bg, settings.KeyBackupCount, "250"); err != nil {
		t.Fatal(err)
	}
	if len(told) != 1 {
		t.Errorf("told again by a save that changed nothing: %v", told)
	}
}

func TestLiveSettings_ARefusedSaveChangesNothingAndTellsNobody(t *testing.T) {
	l := openLive(t)
	told := 0
	l.Subscribe(settings.KeyBackupCount, func() { told++ })
	_, err := l.Set(bg, settings.KeyBackupCount, "2")
	plain, refused := asPlain(t, err)
	if !refused {
		t.Fatalf("Set(backup count, 2) = %v, want a refusal", err)
	}
	// The allowed range, in the setting's own check's words.
	if plain != "Use a whole number from 3 to 1,000." {
		t.Errorf("the refusal doesn't give the range: %q", plain)
	}
	if l.Int(settings.KeyBackupCount) != 100 || told != 0 {
		t.Errorf("after a refused save the copy holds %d and %d were told", l.Int(settings.KeyBackupCount), told)
	}
	if storedSetting(t, l.db, "backup_count") != nil {
		t.Error("a refused save stored something")
	}
}

func TestLiveSettings_AFailedSaveLeavesTheCopy(t *testing.T) {
	l := openLive(t)
	if _, err := l.Set(bg, settings.KeyBackupCount, "250"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.db.Exec(`CREATE TRIGGER fail_save BEFORE UPDATE ON settings BEGIN SELECT RAISE(ABORT, 'forced'); END`); err != nil {
		t.Fatal(err)
	}
	told := 0
	l.Subscribe(settings.KeyBackupCount, func() { told++ })
	_, err := l.Set(bg, settings.KeyBackupCount, "300")
	if plain, refused := asPlain(t, err); err == nil || refused || !strings.Contains(plain, "couldn't save the setting") {
		t.Fatalf("Set with a failing write = %q (refused %v), %v", plain, refused, err)
	}
	if _, err := l.Reset(bg, settings.KeyBackupCount); err == nil {
		t.Fatal("Reset with a failing write returned no error")
	}
	if got := l.Int(settings.KeyBackupCount); got != 250 || told != 0 {
		t.Errorf("after a failed save and a failed Reset the copy holds %d (want 250) and %d were told", got, told)
	}
}

func TestLiveSettings_ResetGoesBackToNotSet(t *testing.T) {
	l := openLive(t)
	if _, err := l.Set(bg, settings.KeyBackupCount, "100"); err != nil { // equal to the default: still chosen
		t.Fatal(err)
	}
	if v, _ := l.Snapshot().Get(settings.KeyBackupCount); !v.Chosen {
		t.Fatal("a saved value equal to the default isn't chosen")
	}
	if _, err := l.Set(bg, settings.KeyBackupCount, "250"); err != nil {
		t.Fatal(err)
	}
	told := 0
	l.Subscribe(settings.KeyBackupCount, func() { told++ })
	if _, err := l.Reset(bg, settings.KeyBackupCount); err != nil {
		t.Fatal(err)
	}
	v, _ := l.Snapshot().Get(settings.KeyBackupCount)
	if v.Chosen || v.Value != "100" || told != 1 {
		t.Errorf("after Reset: chosen %v, value %q, told %d; want not set, 100, once", v.Chosen, v.Value, told)
	}
	if storedSetting(t, l.db, "backup_count") != nil {
		t.Error("Reset stored a copy of the default; it must store nothing")
	}
}

func TestLiveSettings_ClearingTheSyslogServerTellsTheRest(t *testing.T) {
	l := openLive(t)
	for _, kv := range [][2]string{{settings.KeySyslogServer, "logs.example.lan"}, {settings.KeySyslogPort, "6514"}, {settings.KeySyslogProtocol, "tls"}} {
		if _, err := l.Set(bg, kv[0], kv[1]); err != nil {
			t.Fatalf("Set %s: %v", kv[0], err)
		}
	}
	if _, err := l.SetSyslogCertificates(bg, testCerts(t, 2)); err != nil {
		t.Fatal(err)
	}
	if !l.SyslogOn() || len(l.SyslogCertificates()) != 2 {
		t.Fatalf("syslog on %v with %d certificates", l.SyslogOn(), len(l.SyslogCertificates()))
	}
	told := map[string]int{}
	for _, k := range []string{settings.KeySyslogServer, settings.KeySyslogPort, settings.KeySyslogProtocol, settings.KeySyslogMinLevel, settings.KeySyslogCertificate} {
		l.Subscribe(k, func() { told[k]++ })
	}
	if _, err := l.Reset(bg, settings.KeySyslogServer); err != nil {
		t.Fatal(err)
	}
	if l.SyslogOn() || l.Int(settings.KeySyslogPort) != 514 || l.Text(settings.KeySyslogProtocol) != "udp" || len(l.SyslogCertificates()) != 0 {
		t.Errorf("after clearing the server: on %v, port %d, protocol %s, %d certificates", l.SyslogOn(),
			l.Int(settings.KeySyslogPort), l.Text(settings.KeySyslogProtocol), len(l.SyslogCertificates()))
	}
	want := map[string]int{settings.KeySyslogServer: 1, settings.KeySyslogPort: 1, settings.KeySyslogProtocol: 1, settings.KeySyslogCertificate: 1}
	for k, n := range want {
		if told[k] != n {
			t.Errorf("%s's subscriber told %d times, want %d", k, told[k], n)
		}
	}
	if told[settings.KeySyslogMinLevel] != 0 {
		t.Error("the level never changed, but its subscriber was told")
	}
}

func TestLiveSettings_TheListsAreSavedWholeOrNotAtAll(t *testing.T) {
	l := openLive(t)
	told := 0
	l.Subscribe(settings.KeyProxyTrustedCIDRs, func() { told++ })
	if _, err := l.SetTrustedProxies(bg, []string{"192.0.2.5/32", "198.51.100.0/24"}); err != nil {
		t.Fatal(err)
	}
	if got := l.TrustedProxies(); !slices.Equal(got, []string{"192.0.2.5/32", "198.51.100.0/24"}) || told != 1 {
		t.Fatalf("proxies %v, told %d", got, told)
	}
	// A bad address is refused, naming it; the list stays whole.
	_, err := l.SetTrustedProxies(bg, []string{"192.0.2.9/32", "not-an-address"})
	plain, refused := asPlain(t, err)
	if !refused || !strings.Contains(plain, "not-an-address") {
		t.Errorf("a bad address: %q (refused %v)", plain, refused)
	}
	if got := l.TrustedProxies(); !slices.Equal(got, []string{"192.0.2.5/32", "198.51.100.0/24"}) || told != 1 {
		t.Errorf("after the refusal: proxies %v, told %d", got, told)
	}
	// The caller's list isn't the service's own.
	got := l.TrustedProxies()
	got[0] = "changed"
	if l.TrustedProxies()[0] == "changed" {
		t.Error("TrustedProxies hands out the service's own list")
	}
}

func TestLiveSettings_ACertificateThatCantBeReadIsRefusedByItsPlace(t *testing.T) {
	l := openLive(t)
	if _, err := l.Set(bg, settings.KeySyslogServer, "logs.example.lan"); err != nil {
		t.Fatal(err)
	}
	certs := testCerts(t, 2)
	_, err := l.SetSyslogCertificates(bg, []string{certs[0], "-----BEGIN CERTIFICATE-----\nnot one\n-----END CERTIFICATE-----", certs[1]})
	plain, refused := asPlain(t, err)
	if !refused || !strings.HasPrefix(plain, "Certificate 2: ") {
		t.Errorf("an unreadable second certificate: %q (refused %v), want it named \"Certificate 2\"", plain, refused)
	}
	if len(l.SyslogCertificates()) != 0 {
		t.Error("a refused list was partly kept")
	}
}

func TestLiveSettings_ASubscriberThatPanicsDoesntUndoTheSave(t *testing.T) {
	l := openLive(t)
	after := 0
	l.Subscribe(settings.KeyBackupCount, func() { panic("a fault in a subscriber") })
	l.Subscribe(settings.KeyBackupCount, func() { after++ })
	warn, err := l.Set(bg, settings.KeyBackupCount, "250")
	if err != nil {
		t.Fatalf("the save failed because a subscriber did: %v", err)
	}
	if !strings.Contains(warn, "Number of backups kept") || !strings.Contains(warn, "Restart HOPS") {
		t.Errorf("the save's answer doesn't say the setting may not be in use yet: %q", warn)
	}
	if l.Int(settings.KeyBackupCount) != 250 || after != 1 {
		t.Errorf("after a panicking subscriber: copy %d, the next subscriber told %d times", l.Int(settings.KeyBackupCount), after)
	}
}

func TestLiveSettings_AKeyWithNoColumnPanics(t *testing.T) {
	l := openLive(t)
	for name, read := range map[string]func(){
		"Int of a list":       func() { l.Int(settings.KeyProxyTrustedCIDRs) },
		"Bool of the switch":  func() { l.Bool(settings.KeySyslogEnabled) },
		"Text of no setting":  func() { l.Text("no.such_setting") },
		"Int of a choice":     func() { l.Int(settings.KeyLogLevel) },
		"Subscribe to no key": func() { l.Subscribe("no.such_setting", func() {}) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s didn't panic", name)
				}
			}()
			read()
		}()
	}
}

func TestLiveSettings_FreshReadsTheDatabaseAndFailsWhenItCant(t *testing.T) {
	l := openLive(t)
	if _, err := l.Set(bg, settings.KeyBackupCount, "250"); err != nil {
		t.Fatal(err)
	}
	f, err := l.Fresh(bg)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := f.Settings.Get(settings.KeyBackupCount); v.Value != "250" || !v.Chosen {
		t.Errorf("Fresh reads %+v", v)
	}
	if _, err := l.db.Exec(`DELETE FROM settings`); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Fresh(bg); err == nil {
		t.Error("Fresh on a missing row returned no error: the page would show defaults as if saved")
	}
}

// A save that was stored but couldn't be read back is answered as saved, with a warning that names the
// setting and says what to do: never as a failed save (the page would then show the old value as the
// stored one). The copy in memory stays as it was, and no subscriber is told of a value HOPS isn't using.
func TestLiveSettings_SavedButNotReadBackIsAnsweredAsSaved(t *testing.T) {
	l := openLive(t)
	told := 0
	l.Subscribe(settings.KeyBackupCount, func() { told++ })
	// The write touches only the settings row; the read back needs the lists' tables too.
	if _, err := l.db.Exec(`DROP TABLE trusted_proxies`); err != nil {
		t.Fatal(err)
	}
	warn, err := l.Set(bg, settings.KeyBackupCount, "250")
	if err != nil {
		t.Fatalf("a stored save was answered as failed: %v", err)
	}
	want := `"Number of backups kept" was saved, but HOPS couldn't read its settings again, so it may still be using the old value. ` +
		`To be sure it is in use, restart HOPS from Settings › Global settings › Restart HOPS.`
	if warn != want {
		t.Errorf("warning:\n got %s\nwant %s", warn, want)
	}
	var stored int
	if err := l.db.QueryRow(`SELECT backup_count FROM settings WHERE id = 1`).Scan(&stored); err != nil || stored != 250 {
		t.Fatalf("the row holds %d (%v), want the saved 250", stored, err)
	}
	if l.Int(settings.KeyBackupCount) != 100 || told != 0 {
		t.Errorf("the copy is %d and %d subscribers were told, though the read back failed", l.Int(settings.KeyBackupCount), told)
	}
}

// The same certificate twice is refused by both places, as a trusted proxy address is; nothing is kept.
func TestLiveSettings_TheSameCertificateTwiceIsRefusedByItsPlace(t *testing.T) {
	l := openLive(t)
	if _, err := l.Set(bg, settings.KeySyslogServer, "logs.example.lan"); err != nil {
		t.Fatal(err)
	}
	certs := testCerts(t, 2)
	_, err := l.SetSyslogCertificates(bg, []string{certs[0], certs[1], certs[0]})
	plain, refused := asPlain(t, err)
	if !refused || plain != "Certificate 3 is the same as certificate 1. Remove one of them." {
		t.Errorf("a repeat: %q (refused %v)", plain, refused)
	}
	// One pasted entry holding the same certificate twice.
	_, err = l.SetSyslogCertificates(bg, []string{certs[1], certs[0] + "\n" + certs[0]})
	plain, refused = asPlain(t, err)
	if !refused || plain != "Certificate 2 holds the same certificate twice. Remove it, then paste the certificate once." {
		t.Errorf("a repeat inside one entry: %q (refused %v)", plain, refused)
	}
	if len(l.SyslogCertificates()) != 0 {
		t.Error("a refused list was partly kept")
	}
}

// Certificates that each pass but are too long together are refused in those words: never "that is too
// long for a certificate", which sends the admin looking for one long certificate that isn't there.
func TestLiveSettings_CertificatesTooLongTogetherSaySo(t *testing.T) {
	l := openLive(t)
	if _, err := l.Set(bg, settings.KeySyslogServer, "logs.example.lan"); err != nil {
		t.Fatal(err)
	}
	certs := testCerts(t, 200)
	total := 0
	for _, c := range certs {
		total += len(c)
	}
	if total <= 64*1024 {
		t.Fatalf("the test's certificates are only %d bytes together", total)
	}
	_, err := l.SetSyslogCertificates(bg, certs)
	plain, refused := asPlain(t, err)
	if !refused || plain != "Together the certificates are too long (at most 64 KB). Remove one of them." {
		t.Errorf("too long together: %q (refused %v)", plain, refused)
	}
	if len(l.SyslogCertificates()) != 0 {
		t.Error("a refused list was partly kept")
	}
}

// The settings package's own account of which settings hold a value (what the test reader of the packages
// that can't use this service goes by) is the store's: a value is a column, and only a value or a list can
// be followed.
func TestSettingsWithAValueAreTheOnesWithAColumn(t *testing.T) {
	for _, d := range settings.Definitions {
		_, col := settingColumns[d.Key]
		if settings.HasValue(d.Key) != col {
			t.Errorf("%s: settings.HasValue says %v, but it has a column: %v", d.Key, settings.HasValue(d.Key), col)
		}
		if want := settings.HasValue(d.Key) || settings.IsList(d.Key); subscribable(d.Key) != want {
			t.Errorf("%s: can be followed: %v, but the settings package says %v", d.Key, subscribable(d.Key), want)
		}
	}
}
