package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/syslogsend"
)

// LiveSettings is HOPS's settings while it runs (phase 3.5): the one settings row and its three lists
// (trusted proxies, Other names for HOPS, syslog certificates), read once at start and held in memory, so a read never
// touches the database and never fails. Every change goes through here: it is written to the database
// first, in one transaction; then the copy is read again from the row; then the subscribers of each
// setting whose value in effect changed are told, so a background job sees a change without a restart.
//
// It is the settings.Reader the rest of HOPS reads through. A key with no column (a list, syslog's
// old On/Off, or no such setting) read with Text, Int or Bool is a fault in HOPS's code and panics;
// api.TestEverySettingReadHasAColumn calls every key HOPS's code reads.
type LiveSettings struct {
	db *sql.DB

	// write is held for a whole change: the save, the read back and the notices, so two saves can't
	// interleave their notices.
	write sync.Mutex

	mu      sync.RWMutex
	now     *Settings
	proxies []string
	names   []string
	certs   []string
	subs    map[string][]func()
}

// FreshSettings is the settings as the database holds them now (LiveSettings.Fresh).
type FreshSettings struct {
	Settings           *Settings
	TrustedProxies     []string
	HostNames          []string
	SyslogCertificates []string
}

const (
	// settingReadBackWords: after the name of what was saved. The save is in the database; the running HOPS
	// may not be using it yet. Said only on Settings › Global settings, whose Restart HOPS is at its top (Task
	// 5.A8c, U12: a page never sends you to itself). Discovery's New scan saves a setting too, Your domain, and
	// leaves these words out (its scan runs with the domain typed, whatever was saved).
	settingReadBackWords = "%s was saved, but HOPS couldn't read its settings again, so it may still be using the " +
		"old value. To be sure it is in use, click Restart HOPS at the top of this page."
	// settingNotToldWords: after the names of the settings whose subscriber failed.
	settingNotToldWords = "%s was saved, but HOPS couldn't start using it straight away. To be sure it is in use, " +
		"click Restart HOPS at the top of this page."
	certificateNumbered = "Certificate %d: %s"
	// certificateRepeated: the later place, then the first.
	certificateRepeated    = "Certificate %d is the same as certificate %d. Remove one of them."
	certificateTwiceInside = "Certificate %d holds the same certificate twice. Remove it, then paste the certificate once."
	certificatesTooLong    = "Together the certificates are too long (at most %d KB). Remove one of them."
)

// OpenSettings reads the settings row and the three lists into memory. A row that can't be read, or
// isn't there, is a failure: HOPS never runs on every default as if they were the saved settings.
func OpenSettings(ctx context.Context, db *sql.DB) (*LiveSettings, error) {
	l := &LiveSettings{db: db, subs: map[string][]func(){}}
	f, err := l.Fresh(ctx)
	if err != nil {
		return nil, err
	}
	l.now, l.proxies, l.names, l.certs = f.Settings, f.TrustedProxies, f.HostNames, f.SyslogCertificates
	return l, nil
}

// Fresh reads the settings from the database, changing nothing (the Settings page shows these, so a
// database that can't be read is said there, never hidden behind the copy in memory).
func (l *LiveSettings) Fresh(ctx context.Context) (FreshSettings, error) {
	s, err := ReadSettings(ctx, l.db)
	if err != nil {
		return FreshSettings{}, err
	}
	proxies, err := TrustedProxies(ctx, l.db)
	if err != nil {
		return FreshSettings{}, err
	}
	names, err := HostNames(ctx, l.db)
	if err != nil {
		return FreshSettings{}, err
	}
	certs, err := SyslogCertificates(ctx, l.db)
	if err != nil {
		return FreshSettings{}, err
	}
	return FreshSettings{Settings: s, TrustedProxies: proxies, HostNames: names, SyslogCertificates: certs}, nil
}

// Snapshot is every setting as HOPS uses it now.
func (l *LiveSettings) Snapshot() *Settings {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.now
}

// Text is a setting's value in effect, as text (a key with no column panics, as Int).
func (l *LiveSettings) Text(key string) string { return l.Snapshot().mustGet(key).Value }

// Int is a number setting's value in effect.
func (l *LiveSettings) Int(key string) int { return l.Snapshot().Int(key) }

// Bool is a yes/no setting's value in effect.
func (l *LiveSettings) Bool(key string) bool { return l.Snapshot().Bool(key) }

// SyslogOn: sending to a syslog server is On exactly when a server is set (decision 4).
func (l *LiveSettings) SyslogOn() bool { return l.Snapshot().SyslogOn() }

// TrustedProxies is the trusted proxy addresses in use (the caller's own copy).
func (l *LiveSettings) TrustedProxies() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return slices.Clone(l.proxies)
}

// HostNames is Other names for HOPS in use (the caller's own copy): read from memory, never the database, so
// the check of every visit (api.HostCheck) costs nothing.
func (l *LiveSettings) HostNames() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return slices.Clone(l.names)
}

// SyslogCertificates is the certificates trusted for syslog over TLS, one PEM each (the caller's own copy).
func (l *LiveSettings) SyslogCertificates() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return slices.Clone(l.certs)
}

// subscribable: key is a setting with a column, or one of the three lists.
func subscribable(key string) bool {
	_, col := settingColumns[key]
	return col || settings.IsList(key)
}

// Subscribe has fn called after every save that changed key's value in effect. A key that is neither
// a setting with a column nor one of the three lists is a fault in HOPS's code: it panics.
func (l *LiveSettings) Subscribe(key string, fn func()) {
	if !subscribable(key) {
		panic("store: setting " + key + " can't be subscribed to: it has no column and isn't a list")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.subs[key] = append(l.subs[key], fn)
}

// Set checks and saves one setting (chosen, even when equal to the default). warning is not empty
// when the save succeeded but a subscriber couldn't take the change (said to the admin; the save stands).
func (l *LiveSettings) Set(ctx context.Context, key, value string) (warning string, err error) {
	return l.change(ctx, key, func() error { return SetSetting(ctx, l.db, key, value) })
}

// Reset empties one setting, so the running HOPS's default applies (stored as nothing, never as a
// copy of the default).
func (l *LiveSettings) Reset(ctx context.Context, key string) (warning string, err error) {
	return l.change(ctx, key, func() error { return ResetSetting(ctx, l.db, key) })
}

// SetTrustedProxies replaces the list: all of it, or nothing (empty: none, which is also its Reset).
func (l *LiveSettings) SetTrustedProxies(ctx context.Context, cidrs []string) (warning string, err error) {
	return l.change(ctx, settings.KeyProxyTrustedCIDRs, func() error { return SetTrustedProxies(ctx, l.db, cidrs) })
}

// SetHostNames replaces Other names for HOPS: all of it, or nothing (empty: none, which is also its Reset). The
// names in memory change with the save, so a visit by a name added is answered at once, and one by a name
// removed is turned away at once.
func (l *LiveSettings) SetHostNames(ctx context.Context, names []string) (warning string, err error) {
	return l.change(ctx, settings.KeyServerOtherNames, func() error { return SetHostNames(ctx, l.db, names) })
}

// SetSyslogCertificates replaces the list with these certificates (each entry one pasted
// certificate, or several): all of them, or nothing. One that can't be read is refused by its place
// in the list ("Certificate 2: …"), and so is one that is already in the list, as a trusted proxy
// address is. Entries that each pass but are too long together are refused in those words. Empty:
// none, which is also its Reset.
func (l *LiveSettings) SetSyslogCertificates(ctx context.Context, pems []string) (warning string, err error) {
	firstAt := map[string]int{} // a certificate (its DER bytes) and the first place it was seen
	for i, p := range pems {
		certs, err := syslogsend.ParseCerts(p)
		if err == nil && len(certs) == 0 {
			err = fmt.Errorf("It is empty. Remove it, or paste the certificate again.")
		}
		if err != nil {
			return "", &Refused{What: fmt.Sprintf(certificateNumbered, i+1, err.Error()), Technical: fmt.Sprintf("syslog_certificates[%d]", i)}
		}
		for _, c := range certs {
			first, seen := firstAt[string(c.Raw)]
			switch {
			case seen && first == i:
				return "", &Refused{What: fmt.Sprintf(certificateTwiceInside, i+1), Technical: fmt.Sprintf("syslog_certificates[%d] repeats a certificate", i)}
			case seen:
				return "", &Refused{What: fmt.Sprintf(certificateRepeated, i+1, first+1), Technical: fmt.Sprintf("syslog_certificates[%d] = [%d]", i, first)}
			}
			firstAt[string(c.Raw)] = i
		}
	}
	joined := strings.Join(pems, "\n")
	if len(joined) > syslogsend.MaxPEMBytes {
		// The store reads the whole list as one paste, with one limit for the lot: said here in its own
		// words, as no single certificate is too long.
		return "", &Refused{What: fmt.Sprintf(certificatesTooLong, syslogsend.MaxPEMBytes/1024),
			Technical: fmt.Sprintf("syslog_certificates: %d entries, %d bytes together", len(pems), len(joined))}
	}
	return l.change(ctx, settings.KeySyslogCertificate, func() error { return SetSyslogCertificates(ctx, l.db, joined) })
}

// change runs one write of key, then brings the copy up to date and tells the subscribers.
func (l *LiveSettings) change(ctx context.Context, key string, write func() error) (warning string, err error) {
	l.write.Lock()
	defer l.write.Unlock()
	if err := write(); err != nil {
		return "", err
	}
	f, err := l.Fresh(ctx)
	if err != nil {
		// Stored, but the copy in memory is now behind. That is a save with a warning (the page then shows
		// the stored value as stored, with the warning beside it), never a failed save: nothing is passed
		// off as in use, and no subscriber is told of a value HOPS isn't using.
		slog.Error("a setting was saved, but the settings couldn't be read back; the running HOPS keeps the values it had", "component", "settings", "key", key, "error", err)
		return fmt.Sprintf(settingReadBackWords, `"`+SettingLabel(key)+`"`), nil
	}
	l.mu.Lock()
	changed := changedKeys(l.now, f.Settings)
	if !slices.Equal(l.proxies, f.TrustedProxies) {
		changed = append(changed, settings.KeyProxyTrustedCIDRs)
	}
	if !slices.Equal(l.names, f.HostNames) {
		changed = append(changed, settings.KeyServerOtherNames)
	}
	if !slices.Equal(l.certs, f.SyslogCertificates) {
		changed = append(changed, settings.KeySyslogCertificate)
	}
	l.now, l.proxies, l.names, l.certs = f.Settings, f.TrustedProxies, f.HostNames, f.SyslogCertificates
	type told struct {
		key string
		fns []func()
	}
	var tell []told
	for _, k := range changed {
		if fns := l.subs[k]; len(fns) > 0 {
			tell = append(tell, told{k, slices.Clone(fns)})
		}
	}
	l.mu.Unlock()

	var failed []string
	for _, t := range tell {
		for _, fn := range t.fns {
			if !notify(t.key, fn) && !slices.Contains(failed, t.key) {
				failed = append(failed, t.key)
			}
		}
	}
	if len(failed) == 0 {
		return "", nil
	}
	names := make([]string, len(failed))
	for i, k := range failed {
		names[i] = `"` + SettingLabel(k) + `"`
	}
	return fmt.Sprintf(settingNotToldWords, strings.Join(names, ", ")), nil
}

// notify tells one subscriber; false when it panicked (a fault in HOPS, caught here so one job's
// fault can't undo a save or stop the others being told).
func notify(key string, fn func()) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("a setting was saved, but a part of HOPS couldn't take the change", "component", "settings", "key", key, "panic", r)
			ok = false
		}
	}()
	fn()
	return true
}

// changedKeys is the settings whose value in effect differs between two reads, in the definitions' order.
func changedKeys(before, after *Settings) []string {
	var out []string
	for _, v := range after.list {
		if old, ok := before.Get(v.Key); !ok || old.Value != v.Value {
			out = append(out, v.Key)
		}
	}
	return out
}
