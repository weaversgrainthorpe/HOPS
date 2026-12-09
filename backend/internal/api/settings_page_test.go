package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// What the Settings pages rely on when something goes wrong: each failure is said, in plain words, and
// nothing is half-saved or shown as saved when it isn't.

// settingsPage is a signed-in admin's router with the database its settings are in.
func settingsPage(t *testing.T) (*Router, *apiClient) {
	t.Helper()
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	return r, newClient(t, h)
}

func (c *apiClient) settingsAnswer() (int, store.SettingsAnswer, string) {
	c.t.Helper()
	w := c.rawReq("GET", "/api/settings", nil, "")
	var a store.SettingsAnswer
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
			c.t.Fatal(err)
		}
	}
	return w.Code, a, w.Body.String()
}

func (c *apiClient) settingRow(key string) store.SettingRow {
	c.t.Helper()
	code, a, body := c.settingsAnswer()
	if code != http.StatusOK {
		c.t.Fatalf("GET /api/settings: %d %s", code, body)
	}
	for _, s := range a.Settings {
		if s.Key == key {
			return s
		}
	}
	c.t.Fatalf("no row for %s", key)
	return store.SettingRow{}
}

func errorWords(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("not an error answer: %s", w.Body.String())
	}
	return body.Error
}

// refuseWrites makes every write to table fail, as a database that can't be written to does.
func refuseWrites(t *testing.T, r *Router, table string) {
	t.Helper()
	db := settingsDBOf(t, r)
	for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
		if _, err := db.Exec("CREATE TRIGGER no_" + op + "_" + table + " BEFORE " + op + " ON " + table +
			" BEGIN SELECT RAISE(ABORT, 'database is locked'); END"); err != nil {
			t.Fatal(err)
		}
	}
}

// A setting nobody changed is "not chosen": the page says "Default (N)" from this, and the value in
// effect is the running HOPS's default.
func TestSettingsPage_ANeverChangedSettingIsTheDefaultNotChosen(t *testing.T) {
	_, c := settingsPage(t)
	for _, s := range mustRows(t, c) {
		if s.Chosen {
			t.Errorf("%s: chosen on a new HOPS", s.Key)
		}
		if s.List == nil && s.Type != "time_zone" && s.Value != s.Default {
			t.Errorf("%s: value %q isn't the default %q", s.Key, s.Value, s.Default)
		}
	}
}

func mustRows(t *testing.T, c *apiClient) []store.SettingRow {
	t.Helper()
	code, a, body := c.settingsAnswer()
	if code != http.StatusOK || len(a.Settings) == 0 {
		t.Fatalf("GET /api/settings: %d %s", code, body)
	}
	return a.Settings
}

// A saved value is chosen, even one equal to the default; Reset stores "not set" again.
func TestSettingsPage_SaveThenResetIsDefaultAgain(t *testing.T) {
	r, c := settingsPage(t)
	if w := putValue(c, settings.KeyBackupCount, "100"); w.Code != http.StatusOK {
		t.Fatalf("save the default's own number: %d %s", w.Code, w.Body.String())
	}
	if row := c.settingRow(settings.KeyBackupCount); !row.Chosen || row.Value != "100" {
		t.Fatalf("saved 100 (the default's number): %+v, want it chosen", row)
	}
	if w := putValue(c, settings.KeyBackupCount, "250"); w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	if got := r.settings.Int(settings.KeyBackupCount); got != 250 {
		t.Fatalf("the running HOPS uses %d after saving 250", got)
	}
	w := c.rawReq("DELETE", "/api/settings/"+settings.KeyBackupCount, nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("Reset: %d %s", w.Code, w.Body.String())
	}
	if row := c.settingRow(settings.KeyBackupCount); row.Chosen || row.Value != "100" || row.Default != "100" {
		t.Fatalf("after Reset: %+v, want not chosen, the default 100", row)
	}
	var stored any
	if err := settingsDBOf(t, r).QueryRow(`SELECT backup_count FROM settings`).Scan(&stored); err != nil || stored != nil {
		t.Fatalf("after Reset the row holds %v (%v), want nothing", stored, err)
	}
	if got := r.settings.Int(settings.KeyBackupCount); got != 100 {
		t.Fatalf("the running HOPS uses %d after Reset", got)
	}
}

// The settings can't be read: the page is told so (it shows that with Retry), never the defaults as
// if they were saved.
func TestSettingsPage_AReadThatFailsIsSaid(t *testing.T) {
	r, c := settingsPage(t)
	if _, err := settingsDBOf(t, r).Exec(`ALTER TABLE settings RENAME TO settings_gone`); err != nil {
		t.Fatal(err)
	}
	code, _, body := c.settingsAnswer()
	if code != http.StatusInternalServerError {
		t.Fatalf("settings unreadable: %d %s, want 500", code, body)
	}
	if strings.Contains(body, `"settings"`) || strings.Contains(body, "no such table") {
		t.Fatalf("settings unreadable: the answer carries rows or the database's own words: %s", body)
	}
	if !strings.Contains(body, "read") {
		t.Fatalf("settings unreadable: %s, want it to say the settings couldn't be read", body)
	}
}

// A save that fails says so and leaves the stored value; so does a Reset.
func TestSettingsPage_ASaveOrResetThatFailsKeepsTheStoredValue(t *testing.T) {
	r, c := settingsPage(t)
	if w := putValue(c, settings.KeyBackupCount, "250"); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	refuseWrites(t, r, "settings")
	for name, w := range map[string]*httptest.ResponseRecorder{
		"save":  putValue(c, settings.KeyBackupCount, "300"),
		"Reset": c.rawReq("DELETE", "/api/settings/"+settings.KeyBackupCount, nil, ""),
	} {
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("%s with the database refusing writes: %d %s", name, w.Code, w.Body.String())
		}
		words := errorWords(t, w)
		if !strings.Contains(words, "nothing was changed") || strings.Contains(words, "database is locked") {
			t.Errorf("%s: %q, want plain words saying nothing was changed", name, words)
		}
	}
	if row := c.settingRow(settings.KeyBackupCount); !row.Chosen || row.Value != "250" {
		t.Fatalf("after the failures: %+v, want the stored 250", row)
	}
	if got := r.settings.Int(settings.KeyBackupCount); got != 250 {
		t.Fatalf("the running HOPS uses %d, want the stored 250", got)
	}
}

// A value out of range or of the wrong kind is refused naming the setting by its label, then the range in
// the page's own units, and nothing is stored. (The page shows the part after the name beside the setting,
// so the name isn't said twice there.)
func TestSettingsPage_AWrongValueIsRefusedNamingTheSettingAndItsRange(t *testing.T) {
	_, c := settingsPage(t)
	for _, tc := range []struct{ key, value, want string }{
		{settings.KeyBackupCount, "2", `"Number of backups kept": use a whole number from 3 to 1,000.`},
		{settings.KeyBackupCount, "many", `"Number of backups kept": use a whole number from 3 to 1,000.`},
		{settings.KeyStatusCheckIntervalMinutes, "0", `"Check every": use a whole number of minutes from 1 to 1,440.`},
		{settings.KeyUploadMaxBytesIcon, "1", `"Largest icon": use a size from 1 MB to 10 MB.`},
		{settings.KeyStatusChecksEnabled, "perhaps", `"Check whether tiles are up": choose On or Off.`},
		{settings.KeyLogLevel, "loud", `"` + store.SettingLabel(settings.KeyLogLevel) + `": choose one of the options in the list.`},
		// A refusal that isn't about the value names the setting too.
		{settings.KeySyslogPort, "6514", `"` + store.SettingLabel(settings.KeySyslogPort) + `": save a syslog server first: type your syslog server's name or address in Server and click Save, then change this.`},
	} {
		w := putValue(c, tc.key, tc.value)
		if got := errorWords(t, w); w.Code != http.StatusBadRequest || got != tc.want {
			t.Errorf("%s=%q: %d\n got %s\nwant %s", tc.key, tc.value, w.Code, got, tc.want)
		}
		if row := c.settingRow(tc.key); row.Chosen {
			t.Errorf("%s=%q was refused, yet the row is chosen: %+v", tc.key, tc.value, row)
		}
	}
}

// A refusal that begins with a name keeps its capitals ("HOPS …"), and a list's refusal already names the
// entry, so it is left as it is.
func TestSettingRefusalWords(t *testing.T) {
	for _, tc := range []struct{ key, plain, want string }{
		{settings.KeyBackupCount, "Use a whole number from 3 to 1,000.", `"Number of backups kept": use a whole number from 3 to 1,000.`},
		{settings.KeyBackupCount, "HOPS can't use that.", `"Number of backups kept": HOPS can't use that.`},
		{settings.KeyBackupCount, "", ""},
		{settings.KeyProxyTrustedCIDRs, "192.0.2.9 is in the list twice. Remove one of them.", "192.0.2.9 is in the list twice. Remove one of them."},
		{settings.KeySyslogCertificate, "Certificate 2: That isn't a certificate.", "Certificate 2: That isn't a certificate."},
		{settings.KeySyslogEnabled, "Syslog is On while a server is set.", "Syslog is On while a server is set."},
	} {
		if got := settingRefusalWords(tc.key, tc.plain); got != tc.want {
			t.Errorf("%s %q:\n got %s\nwant %s", tc.key, tc.plain, got, tc.want)
		}
	}
}

// A save HOPS stored but couldn't read back is answered as saved, with a warning that names the setting:
// never as a failed save, which the page would show as the old value still stored.
func TestSettingsPage_SavedButNotReadBackIsAnsweredAsSavedWithAWarning(t *testing.T) {
	r, c := settingsPage(t)
	// The write touches only the settings row; the read back needs the lists' tables too.
	if _, err := settingsDBOf(t, r).Exec(`DROP TABLE trusted_proxies`); err != nil {
		t.Fatal(err)
	}
	w := putValue(c, settings.KeyBackupCount, "250")
	var saved store.SettingSaved
	if err := json.Unmarshal(w.Body.Bytes(), &saved); err != nil || w.Code != http.StatusOK || !saved.Success {
		t.Fatalf("the save: %d %s", w.Code, w.Body.String())
	}
	want := `"Number of backups kept" was saved, but HOPS couldn't read its settings again, so it may still be using the old value. ` +
		`To be sure it is in use, restart HOPS from Settings › Global settings › Restart HOPS.`
	if saved.Warning != want {
		t.Fatalf("warning:\n got %s\nwant %s", saved.Warning, want)
	}
	var stored int
	if err := settingsDBOf(t, r).QueryRow(`SELECT backup_count FROM settings WHERE id = 1`).Scan(&stored); err != nil || stored != 250 {
		t.Fatalf("the row holds %d (%v), want the saved 250", stored, err)
	}
}

// The trusted proxies list is saved whole or not at all, and a bad address is named.
func TestSettingsPage_TrustedProxiesAreSavedWholeOrNotAtAll(t *testing.T) {
	_, c := settingsPage(t)
	if w := putList(c, settings.KeyProxyTrustedCIDRs, "192.0.2.0/24"); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	w := putList(c, settings.KeyProxyTrustedCIDRs, "198.51.100.0/24", "not-an-address", "203.0.113.7/32")
	if w.Code != http.StatusBadRequest || !strings.Contains(errorWords(t, w), "not-an-address") {
		t.Fatalf("a bad address in the list: %d %s, want 400 naming it", w.Code, w.Body.String())
	}
	row := c.settingRow(settings.KeyProxyTrustedCIDRs)
	if len(row.List) != 1 || row.List[0].Value != "192.0.2.0/24" {
		t.Fatalf("after the refused list: %+v, want the list as it was", row.List)
	}
	// A value where a list belongs (or the other way round) is a fault in the page, never a save.
	if w := putValue(c, settings.KeyProxyTrustedCIDRs, `["198.51.100.0/24"]`); w.Code != http.StatusBadRequest {
		t.Fatalf("a value for the list: %d", w.Code)
	}
	if w := putList(c, settings.KeyBackupCount, "250"); w.Code != http.StatusBadRequest {
		t.Fatalf("a list for a number: %d", w.Code)
	}
	// Reset: none.
	if w := c.rawReq("DELETE", "/api/settings/"+settings.KeyProxyTrustedCIDRs, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("Reset: %d %s", w.Code, w.Body.String())
	}
	if row := c.settingRow(settings.KeyProxyTrustedCIDRs); len(row.List) != 0 || row.Chosen {
		t.Fatalf("after Reset: %+v", row)
	}
}

// Syslog: On is "a server is saved", shown as it is; an unreadable certificate is refused by its
// place in the list, and the list is whole or not at all; each certificate is listed by name and
// last day.
func TestSettingsPage_SyslogCertificatesAreAList(t *testing.T) {
	_, c := settingsPage(t)
	if w := putValue(c, settings.KeySyslogServer, "logs.example.lan"); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	good := pageTestCert(t, "logs.example.lan")
	w := putList(c, settings.KeySyslogCertificate, good, "-----BEGIN CERTIFICATE-----\nnot one\n-----END CERTIFICATE-----")
	if w.Code != http.StatusBadRequest || !strings.HasPrefix(errorWords(t, w), "Certificate 2: ") {
		t.Fatalf("an unreadable second certificate: %d %s, want it named", w.Code, w.Body.String())
	}
	if row := c.settingRow(settings.KeySyslogCertificate); len(row.List) != 0 {
		t.Fatalf("a refused list was partly kept: %+v", row.List)
	}
	if w := putList(c, settings.KeySyslogCertificate, good); w.Code != http.StatusOK {
		t.Fatalf("one good certificate: %d %s", w.Code, w.Body.String())
	}
	row := c.settingRow(settings.KeySyslogCertificate)
	if len(row.List) != 1 || row.List[0].Name != "logs.example.lan" || row.List[0].ExpiresAt != "2031-01-02T03:04:05Z" ||
		!strings.Contains(row.List[0].Value, "BEGIN CERTIFICATE") {
		t.Fatalf("the saved certificate: %+v, want its name and last day (UTC with a Z)", row.List)
	}
	// Clearing the server turns syslog Off, and its certificates go with it: nothing is kept for a
	// server that is no longer set.
	if w := putValue(c, settings.KeySyslogServer, ""); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	_, a, _ := c.settingsAnswer()
	if a.SyslogOn {
		t.Error("the server was cleared, yet syslog is On")
	}
	if row := c.settingRow(settings.KeySyslogCertificate); len(row.List) != 0 {
		t.Errorf("the server was cleared, the certificates stayed: %+v", row.List)
	}
}

// A part of HOPS that can't take a saved change doesn't undo the save: the save is answered as saved,
// with what to do, in plain words.
func TestSettingsPage_ASubscriberThatFailsIsSaidAndTheSaveStands(t *testing.T) {
	r, c := settingsPage(t)
	r.settings.Subscribe(settings.KeyBackupCount, func() { panic("a fault in a subscriber") })
	w := putValue(c, settings.KeyBackupCount, "250")
	var saved store.SettingSaved
	if err := json.Unmarshal(w.Body.Bytes(), &saved); err != nil || w.Code != http.StatusOK || !saved.Success {
		t.Fatalf("the save: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(saved.Warning, "was saved, but") || !strings.Contains(saved.Warning, "Restart HOPS") ||
		strings.Contains(saved.Warning, "a fault in a subscriber") {
		t.Fatalf("warning %q, want plain words saying it was saved and what to do", saved.Warning)
	}
	if row := c.settingRow(settings.KeyBackupCount); row.Value != "250" {
		t.Fatalf("the save didn't stand: %+v", row)
	}
}

// The settings routes are the admin's: a visitor gets nothing from them, on any method.
func TestSettingsPage_NothingForAVisitor(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	for _, m := range []string{"GET", "PUT", "DELETE"} {
		path := "/api/settings"
		if m != "GET" {
			path += "/" + settings.KeyBackupCount
		}
		req := httptest.NewRequest(m, path, strings.NewReader(`{"value":"250"}`))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s signed out: %d, want 401", m, path, w.Code)
		}
	}
}

// pageTestCert is a self-signed certificate for name, as PEM, with a fixed last day.
func pageTestCert(t *testing.T, name string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    time.Unix(0, 0),
		NotAfter:     time.Date(2031, 1, 2, 3, 4, 5, 0, time.UTC),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}
