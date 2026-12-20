package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/pem"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/syslogsend"
)

// The settings service (design §2.7, plan phase 1.5): it reads and writes the one settings row and
// the three list tables (trusted_proxies, host_names, syslog_certificates). It is here, in the store, beside the
// table it serves: the table is built here from the settings definitions (settings_schema.go), and
// the key → column map, the refusal and failure types and the one-connection tests are here too, so
// nothing is written twice. The definitions stay in package settings, the one source of each
// setting's type, limits, default, words and "needs a restart" (R25, R28); today's app_settings
// service there is untouched until the Settings pages switch over (phase 3.5).
//
// Empty means "the default" (one spelling: NULL; an empty text is stored as NULL too); a value means
// the admin chose it, even if it equals the default; Reset empties it. So a later release's better
// default reaches every install that didn't choose (owner, 2026-11-28, item 3).

// SettingValue is one setting as HOPS uses it now.
type SettingValue struct {
	Key   string
	Value string // in effect: the chosen value, or the running HOPS's default; in Set's text form
	// Default is the running HOPS's default, for "Default (N)".
	Default string
	// Chosen: a value is stored (even one equal to the default). Reset empties it.
	Chosen bool
	// Stored is the stored value when it can't be used (Unusable says why); "" otherwise.
	Stored string
	// Unusable says, in plain words, why a stored value can't be used; the default is used meanwhile.
	Unusable        string
	RestartRequired bool // R25: the setting only takes effect after a restart, and says so
}

// Settings is every setting with a column, in the definitions' order.
type Settings struct {
	list  []SettingValue
	byKey map[string]int
}

// All is every setting, in the definitions' order.
func (s *Settings) All() []SettingValue { return append([]SettingValue(nil), s.list...) }

// Get is one setting; false for a key with no column (a list, syslog's On/Off, or no such setting).
func (s *Settings) Get(key string) (SettingValue, bool) {
	i, ok := s.byKey[key]
	if !ok {
		return SettingValue{}, false
	}
	return s.list[i], true
}

// Int is a number setting's value in effect. A key with no column, or one that isn't a number, is a
// fault in HOPS's code, never a quiet 0: it panics, so the first test that reads it fails.
func (s *Settings) Int(key string) int {
	v := s.mustGet(key)
	n, err := strconv.Atoi(v.Value)
	if err != nil {
		panic(fmt.Sprintf("store: setting %s is not a number: %v", key, err))
	}
	return n
}

// Bool is a yes/no setting's value in effect (a key with no column panics, as Int).
func (s *Settings) Bool(key string) bool {
	v := s.mustGet(key)
	if v.Value != "true" && v.Value != "false" {
		panic("store: setting " + key + " is not a yes/no setting")
	}
	return v.Value == "true"
}

func (s *Settings) mustGet(key string) SettingValue {
	v, ok := s.Get(key)
	if !ok {
		panic("store: setting " + key + " has no column in the settings row")
	}
	return v
}

// SyslogOn: sending to a syslog server is On exactly when a server is set (decision 4: no separate
// switch, so there is no server kept while syslog is Off).
func (s *Settings) SyslogOn() bool {
	v, _ := s.Get(settings.KeySyslogServer)
	return v.Value != ""
}

// Unusable is every setting whose stored value can't be used, for a notice.
func (s *Settings) Unusable() []SettingValue {
	var out []SettingValue
	for _, v := range s.list {
		if v.Unusable != "" {
			out = append(out, v)
		}
	}
	return out
}

// The plain words of the settings service (R4): what couldn't be done and what to do.
const (
	settingsReadFailed = "couldn't read HOPS's settings. Reload the page; if it keeps happening, restart HOPS from " +
		"Settings › Global settings"
	settingsRowMissing = "couldn't read HOPS's settings: they are missing from its database. Restore your latest " +
		"backup in Settings › Backups"
	settingSaveFailed = "couldn't save the setting, nothing was changed. Try again; if it keeps happening, restart " +
		"HOPS from Settings › Global settings"
	settingFault = "couldn't save the setting, nothing was changed. " + plainerr.FaultInHOPS + ". If it keeps " +
		"happening, reinstall this release"
	syslogSwitchWords = "Syslog is On while a server is set: type your syslog server's name or address in Server " +
		"to turn it on, or clear Server to turn it off."
	duplicateProxy = "%s is in the list twice. Remove one of them."
	duplicateName  = "The name %s is in the list twice. Remove one of them."
	// sameNetwork: the second spelling, then the first.
	sameNetwork = "%s is in the list twice: it is the same network as %s. Remove one of them."
	// syslogNeedsServer: nothing of syslog's is kept without a server (owner, 2026-11-28).
	syslogNeedsServer = "Save a syslog server first: type your syslog server's name or address in Server and " +
		"click Save, then change this."
)

// syslogRest is syslog's settings other than its server. Owner, 2026-11-28 ("Cleared with the server
// (Recommended)"): "clearing the server clears the rest; turning syslog on again starts from the
// defaults". So clearing the server empties these and the certificates in the same transaction, and
// none of them can be set while there is no server.
var syslogRest = []string{settings.KeySyslogPort, settings.KeySyslogProtocol, settings.KeySyslogMinLevel}

// syslogServerSet: the row has a syslog server (read inside the transaction that depends on it).
func syslogServerSet(ctx context.Context, q querier) (bool, error) {
	var set bool
	err := q.QueryRowContext(ctx, "SELECT syslog_server IS NOT NULL FROM settings WHERE id = 1").Scan(&set)
	if errors.Is(err, sql.ErrNoRows) {
		return false, failure(settingsRowMissing, "reading settings.syslog_server: there is no row 1", err)
	}
	if err != nil {
		return false, failure(settingSaveFailed, "reading settings.syslog_server", err)
	}
	return set, nil
}

func needsSyslogServer(ctx context.Context, q querier, what string) error {
	set, err := syslogServerSet(ctx, q)
	if err != nil {
		return err
	}
	if !set {
		return &Refused{What: syslogNeedsServer, Technical: what + ": there is no syslog_server"}
	}
	return nil
}

// unusableWords is what the setting's row and the page's banner say for a stored value HOPS can't use: that
// the default is in use and how to end that, then the setting's own rule ("Use a size from 1 MB to 10 MB.").
// The stored value itself is not in the words: it is as the column holds it (bytes for a size, hours for a
// number of days), which the page never shows; SettingValue.Stored keeps it for the log.
func unusableWords(err error) string {
	return "The saved value can't be used, so HOPS uses its default until you save this setting again. " + sentenceOf(err.Error())
}

// sentenceOf is s as a sentence: a capital first, a full stop last.
func sentenceOf(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	first, size := utf8.DecodeRuneInString(s)
	s = string(unicode.ToUpper(first)) + s[size:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// ReadSettings reads every setting from the one row, at the running HOPS's defaults.
func ReadSettings(ctx context.Context, db *sql.DB) (*Settings, error) {
	return readSettingsFrom(ctx, db, settings.Definitions)
}

// readSettingsFrom reads the row with the given definitions (a test gives a later release's).
func readSettingsFrom(ctx context.Context, q querier, defs []settings.Definition) (*Settings, error) {
	var defsWithCol []settings.Definition
	var cols []string
	for _, d := range defs {
		if c, ok := settingColumns[d.Key]; ok {
			defsWithCol = append(defsWithCol, d)
			cols = append(cols, c)
		}
	}
	raw := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range raw {
		dest[i] = &raw[i]
	}
	err := q.QueryRowContext(ctx, "SELECT "+strings.Join(cols, ", ")+" FROM settings WHERE id = 1").Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, failure(settingsRowMissing, "reading the settings row: there is no row 1", err)
	}
	if err != nil {
		return nil, failure(settingsReadFailed, "reading the settings row", err)
	}
	s := &Settings{byKey: make(map[string]int, len(cols))}
	for i, d := range defsWithCol {
		v := SettingValue{Key: d.Key, Value: d.Default, Default: d.Default, RestartRequired: d.RestartRequired}
		if raw[i] != nil {
			v.Chosen = true
			text, err := settingText(d, raw[i])
			if err == nil {
				text, err = settings.CheckValue(d.Key, text)
			}
			if err != nil {
				v.Stored = fmt.Sprint(raw[i])
				v.Unusable = unusableWords(err)
			} else {
				v.Value = text
			}
		}
		s.byKey[d.Key] = len(s.list)
		s.list = append(s.list, v)
	}
	return s, nil
}

// settingText is a stored value in Set's text form ("true"/"false", "8080", "info").
func settingText(d settings.Definition, raw any) (string, error) {
	switch x := raw.(type) {
	case int64:
		if d.Type == "bool" {
			return strconv.FormatBool(x == 1), nil
		}
		return strconv.FormatInt(x, 10), nil
	case string:
		return x, nil
	}
	return "", errors.New("it is stored in a form HOPS can't read.")
}

// settingArg is a checked value as its column holds it: a number, 0/1, a text, or NULL for an empty
// text (the one spelling of "the default").
func settingArg(d settings.Definition, v string) (any, error) {
	switch d.Type {
	case "log_level":
		// Its check takes a level in any case (today's Set keeps it as typed); the column holds it in
		// small letters, so what the check accepts is always saved.
		return strings.ToLower(v), nil
	case "bool":
		if v == "true" {
			return 1, nil
		}
		return 0, nil
	case "int", "duration_seconds", "duration_minutes", "duration_hours", "bytes":
		return strconv.Atoi(v)
	}
	if v == "" {
		return nil, nil
	}
	return v, nil
}

// settingFor is a key's column and definition, or why it can't be set as one.
func settingFor(key string) (string, settings.Definition, error) {
	if key == settings.KeySyslogEnabled {
		return "", settings.Definition{}, &Refused{What: syslogSwitchWords,
			Technical: key + ": decision 4, syslog is On exactly when syslog_server is set"}
	}
	col, ok := settingColumns[key]
	d, known := definitionFor(key)
	if !ok || !known {
		why := "no such setting"
		if w := settingsElsewhere[key]; w != "" {
			why = "not a column: " + w
		}
		return "", settings.Definition{}, failure(settingFault, "setting "+key, errors.New(why))
	}
	return col, d, nil
}

// SetSetting checks value with the setting's own check (the same plain words as today's Set) and
// stores it: chosen, even when it equals the default. An empty text is stored as empty: the default.
func SetSetting(ctx context.Context, db *sql.DB, key, value string) error {
	col, arg, err := checkedSetting(key, value)
	if err != nil {
		return err
	}
	return writeSettingOf(ctx, db, key, col, arg)
}

// checkedSetting is key's column and value as stored, once value passes the setting's own check (SetSetting's words).
func checkedSetting(key, value string) (string, any, error) {
	col, d, err := settingFor(key)
	if err != nil {
		return "", nil, err
	}
	v, err := settings.CheckValue(key, value)
	if err != nil {
		return "", nil, &Refused{What: err.Error(), Technical: "settings." + col + " (" + key + ")"}
	}
	arg, err := settingArg(d, v)
	if err != nil {
		return "", nil, failure(settingFault, "settings."+col+": the checked value isn't a number", err)
	}
	return col, arg, nil
}

// ResetSetting empties a setting, so the running HOPS's default applies (and a later release's).
func ResetSetting(ctx context.Context, db *sql.DB, key string) error {
	col, _, err := settingFor(key)
	if err != nil {
		return err
	}
	return writeSettingOf(ctx, db, key, col, nil)
}

// writeSettingOf writes one setting in one transaction with what goes with it: a syslog setting other
// than the server needs a server; clearing the server clears the rest of syslog's (owner, 2026-11-28).
func writeSettingOf(ctx context.Context, db *sql.DB, key, col string, arg any) error {
	return inTx(ctx, db, func(q querier) error { return writeSettingIn(ctx, q, key, col, arg) })
}

// writeSettingIn is writeSettingOf inside q, a transaction the caller owns.
func writeSettingIn(ctx context.Context, q querier, key, col string, arg any) error {
	if arg != nil && slices.Contains(syslogRest, key) {
		if err := needsSyslogServer(ctx, q, "settings."+col); err != nil {
			return err
		}
	}
	if err := writeSetting(ctx, q, col, arg); err != nil {
		return err
	}
	if key != settings.KeySyslogServer || arg != nil {
		return nil
	}
	for _, k := range syslogRest {
		if err := writeSetting(ctx, q, settingColumns[k], nil); err != nil {
			return err
		}
	}
	if _, err := q.ExecContext(ctx, "DELETE FROM syslog_certificates"); err != nil {
		return failure(settingSaveFailed, "clearing syslog_certificates with the server", err)
	}
	return nil
}

func writeSetting(ctx context.Context, q querier, col string, arg any) error {
	// The database's own rules hold the same limits as the check before (settings_schema.go), so a
	// refusal here is a fault, not the admin's mistake.
	res, err := q.ExecContext(ctx, "UPDATE settings SET "+col+" = ? WHERE id = 1", arg)
	if err != nil {
		return failure(settingSaveFailed, "writing settings."+col, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return failure(settingSaveFailed, "writing settings."+col, err)
	} else if n != 1 {
		return failure(settingsRowMissing, "writing settings."+col+": there is no row 1", nil)
	}
	return nil
}

// TrustedProxies is the trusted proxy addresses (empty: none, the default), as typed, in address
// order (192.0.2.9/32 before 192.0.2.10/32; IPv4 before IPv6; a shorter range first), sorted here
// because the table keeps no order of its own.
func TrustedProxies(ctx context.Context, db *sql.DB) ([]string, error) {
	list, err := readList(ctx, db, "SELECT cidr FROM trusted_proxies")
	if err != nil {
		return nil, err
	}
	slices.SortFunc(list, func(a, b string) int {
		pa, okA := settings.ProxyRange(a)
		pb, okB := settings.ProxyRange(b)
		if !okA || !okB { // not written by SetTrustedProxies: kept, in text order, last
			return cmp.Or(cmp.Compare(boolInt(!okA), boolInt(!okB)), strings.Compare(a, b))
		}
		return cmp.Or(pa.Addr().Compare(pb.Addr()), cmp.Compare(pa.Bits(), pb.Bits()), strings.Compare(a, b))
	})
	return list, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SetTrustedProxies replaces the list in one transaction: all of it, or nothing. An empty list is
// none (the default, so it is also the Reset).
func SetTrustedProxies(ctx context.Context, db *sql.DB, cidrs []string) error {
	if err := settings.CheckList(settings.KeyProxyTrustedCIDRs, cidrs); err != nil {
		return &Refused{What: err.Error(), Technical: "trusted_proxies"}
	}
	// The same network written two ways (2001:DB8::/32 and 2001:db8::/32, 192.0.2.0/24 and
	// 192.0.2.5/24) is the same network: refused, naming the second spelling. Each is kept as typed.
	seen := map[netip.Prefix]string{}
	for _, c := range cidrs {
		p, ok := settings.ProxyRange(c)
		if !ok {
			return failure(settingFault, "trusted proxy "+c+" passed its check but isn't a range", errFaultInHOPS)
		}
		p = p.Masked()
		if first, ok := seen[p]; ok {
			what := fmt.Sprintf(duplicateProxy, c)
			if first != c {
				what = fmt.Sprintf(sameNetwork, c, first)
			}
			return &Refused{What: what, Technical: "trusted_proxies: the same network as an earlier entry"}
		}
		seen[p] = c
	}
	return replaceList(ctx, db, "trusted_proxies", "INSERT INTO trusted_proxies (cidr) VALUES (?)", len(cidrs),
		func(i int) []any { return []any{cidrs[i]} }, nil)
}

// HostNames is Other names for HOPS (empty: none, the default), in name order, sorted here because the table
// keeps no order of its own.
func HostNames(ctx context.Context, db *sql.DB) ([]string, error) {
	list, err := readList(ctx, db, "SELECT name FROM host_names")
	if err != nil {
		return nil, err
	}
	slices.Sort(list)
	return list, nil
}

// SetHostNames replaces Other names for HOPS in one transaction: all of it, or nothing. Each name is kept as
// the setting's check answers it (lower-cased, without a final dot, as browsers send it); the same name twice is
// refused, naming it. An empty list is none (the default, so it is also the Reset).
func SetHostNames(ctx context.Context, db *sql.DB, names []string) error {
	if err := settings.CheckList(settings.KeyServerOtherNames, names); err != nil {
		return &Refused{What: err.Error(), Technical: "host_names"}
	}
	kept := make([]string, len(names))
	seen := map[string]bool{}
	for i, n := range names {
		k, err := settings.HostNameEntry(n)
		if err != nil {
			return failure(settingFault, "other name "+n+" passed its check but isn't a name", errFaultInHOPS)
		}
		if seen[k] {
			return &Refused{What: fmt.Sprintf(duplicateName, k), Technical: "host_names: the same name as an earlier entry"}
		}
		seen[k], kept[i] = true, k
	}
	return replaceList(ctx, db, "host_names", "INSERT INTO host_names (name) VALUES (?)", len(kept),
		func(i int) []any { return []any{kept[i]} }, nil)
}

// SyslogCertificates is the certificates HOPS trusts for syslog over TLS, one each, in the order
// pasted (empty: none, the default).
func SyslogCertificates(ctx context.Context, db *sql.DB) ([]string, error) {
	return readList(ctx, db, "SELECT pem FROM syslog_certificates ORDER BY position")
}

// SetSyslogCertificates checks what was pasted with syslog's own check (the same words as today) and
// keeps one row per certificate, in one transaction: all of them, or nothing. Blank is none.
// Certificates need a syslog server (owner, 2026-11-28); clearing them never does.
func SetSyslogCertificates(ctx context.Context, db *sql.DB, pasted string) error {
	certs, err := syslogsend.ParseCerts(pasted)
	if err != nil {
		return &Refused{What: err.Error(), Technical: "syslog_certificates"}
	}
	pems := make([]string, len(certs))
	for i, c := range certs {
		pems[i] = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}))
	}
	return replaceList(ctx, db, "syslog_certificates", "INSERT INTO syslog_certificates (position, pem) VALUES (?, ?)",
		len(pems), func(i int) []any { return []any{i, pems[i]} }, func(q querier) error {
			if len(pems) == 0 {
				return nil
			}
			return needsSyslogServer(ctx, q, "syslog_certificates")
		})
}

func readList(ctx context.Context, db *sql.DB, query string) ([]string, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, failure(settingsReadFailed, query, err)
	}
	defer func() { _ = rows.Close() }() // read-only; an error reading is returned by rows.Err below
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, failure(settingsReadFailed, query, err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, failure(settingsReadFailed, query, err)
	}
	return out, nil
}

// replaceList replaces a list in one transaction; first, inside it, the check given (nil: none).
func replaceList(ctx context.Context, db *sql.DB, table, insert string, n int, args func(int) []any,
	first func(querier) error) error {
	return inTx(ctx, db, func(q querier) error {
		if first != nil {
			if err := first(q); err != nil {
				return err
			}
		}
		if _, err := q.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return failure(settingSaveFailed, "clearing "+table, err)
		}
		for i := 0; i < n; i++ {
			if _, err := q.ExecContext(ctx, insert, args(i)...); err != nil {
				return failure(settingSaveFailed, fmt.Sprintf("writing row %d of %s", i+1, table), err)
			}
		}
		return nil
	})
}

// HelpersAddress is the address the HOPS helpers page gives a helper to reach HOPS; "" when none is
// set. It has its own column and no definition (owner, 2026-11-28: "Its own column, explained").
func HelpersAddress(ctx context.Context, db *sql.DB) (string, error) {
	var v sql.NullString
	err := db.QueryRowContext(ctx, "SELECT helpers_address FROM settings WHERE id = 1").Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", failure(settingsRowMissing, "reading settings.helpers_address: there is no row 1", err)
	}
	if err != nil {
		return "", failure(settingsReadFailed, "reading settings.helpers_address", err)
	}
	return v.String, nil
}

// HelpersAddressBadWords is the refusal of an address for helpers that isn't one (Settings › HOPS helpers shows
// it under the address typed).
const HelpersAddressBadWords = "The HOPS address for helpers must be a full http:// or https:// address, like " +
	"http://hops.example.lan:8080, with nothing after the address but an optional path."

// helpersAddressLimit is the longest address for helpers, in bytes.
const helpersAddressLimit = 512

// SetHelpersAddress checks and stores the address for helpers, and answers it as stored. Empty or blank is
// none (stored empty). Otherwise it must be http(s)://host[:port][/path], at most 512 characters, with no user,
// query, fragment, space or control character; spaces around it and a trailing slash go. Anything else is
// refused (*Refused, HelpersAddressBadWords) and nothing is stored.
func SetHelpersAddress(ctx context.Context, db *sql.DB, addr string) (string, error) {
	a, err := checkHelpersAddress(addr)
	if err != nil {
		return "", err
	}
	var arg any
	if a != "" {
		arg = a
	}
	if err := inTx(ctx, db, func(q querier) error { return writeSetting(ctx, q, "helpers_address", arg) }); err != nil {
		return "", err
	}
	return a, nil
}

// checkHelpersAddress is SetHelpersAddress's check: the address as it is stored, or the refusal.
func checkHelpersAddress(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	refused := func(why string) error {
		return &Refused{What: HelpersAddressBadWords, Technical: "settings.helpers_address: " + why}
	}
	if len(s) > helpersAddressLimit {
		return "", refused(fmt.Sprintf("%d bytes, over %d", len(s), helpersAddressLimit))
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", refused("a space or control character")
		}
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(s, "#") {
		return "", refused("not http(s)://host[:port][/path]")
	}
	return strings.TrimRight(s, "/"), nil
}
