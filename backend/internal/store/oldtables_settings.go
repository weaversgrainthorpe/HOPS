package store

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/syslogsend"
)

// The old app_settings → the one settings row and its two lists (design §2.7; the
// owner's answers: one typed row, only what was chosen stored, syslog cleared with the server, the log level
// in small letters, trusted proxies by address).
//
//   - Decision 6 ("Equal to old default = not chosen"): a value equal to the default of the release that
//     wrote it (releasedSettingDefaults; a 3.2 build's are today's) is stored empty, so HOPS's default (and
//     a later release's better one) applies. Each one whose default has changed is listed with the old and
//     the new value; the rest are counted in one line.
//   - Any other value is chosen and kept, checked with the setting's own check: a number outside today's
//     limits is brought inside them (listed), except Number of backups kept, which then follows the default
//     (as HOPS does today, Task 172; listed); a value HOPS can't use is dropped (listed).
//   - 3.0 and 3.1's three backup settings become Number of backups kept: what they actually kept, "Always keep
//     the newest" capped by "Never keep more than" (owner, 2026-12-05: "what it actually had").
//   - Decision 4: syslog is On exactly when its server is set. A server kept while syslog was Off, and
//     syslog's other settings with no server, are not kept (listed when they weren't the defaults).
//   - A setting this HOPS doesn't know is not kept (listed).

// The 3.0 and 3.1 backup settings (git show v3.1.0:backend/internal/settings/settings.go, lines 195-210),
// read only here; Number of backups kept is what they actually kept (settings.OldBackupNumber).
const (
	oldKeyBackupKeepCount = "backup.keep_count"
	oldKeyBackupKeepDays  = "backup.keep_days"
	oldKeyBackupMaxCount  = "backup.max_count"
)

// testBuildHelpersAddress is the address computers use to reach HOPS, which a 3.2 build wrote straight into
// app_settings: not carried (owner, 2026-11-29: helpers are new in 3.2), said in plain words (F4).
const testBuildHelpersAddress = "helpers.address"

// retiredSettingLabels name the settings HOPS no longer has, as their rows did.
var retiredSettingLabels = map[string]string{
	oldKeyBackupKeepCount: "Always keep the newest",
	oldKeyBackupKeepDays:  "Also keep every backup newer than",
	oldKeyBackupMaxCount:  "Never keep more than",
}

// oldDefault is the default the form's release seeded for key, and whether it had the setting.
func oldDefault(form OldForm, key string) (string, bool) {
	if form == OldHOPS32Dev {
		if d, ok := definitionFor(key); ok {
			return d.Default, true
		}
		return "", false
	}
	v, ok := releasedSettingDefaults[form][key]
	return v, ok
}

// sameSetting: two texts of one setting are the same value (a number by its value, a level in any case).
func sameSetting(d settings.Definition, a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	switch d.Type {
	case "int", "duration_seconds", "duration_minutes", "duration_hours", "bytes":
		x, e1 := strconv.Atoi(a)
		y, e2 := strconv.Atoi(b)
		return e1 == nil && e2 == nil && x == y
	case "log_level", "bool":
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (c *oldConv) settings() error {
	old := map[string]string{}
	var order []string
	for _, r := range c.d.rows["app_settings"] {
		k := r.text("key")
		if _, dup := old[k]; !dup {
			order = append(order, k)
		}
		old[k] = r.text("value")
	}
	set := map[string]any{} // column → value
	atDefault := 0
	// kept: settings the admin had changed, left as they were (a value brought inside today's limits wasn't, and
	// has its own line); the one settings line says so (owner, 2026-12-05, line 2).
	kept := 0
	syslogOn := strings.EqualFold(strings.TrimSpace(old[settings.KeySyslogEnabled]), "true")
	server := strings.TrimSpace(old[settings.KeySyslogServer])
	if syslogOn && server != "" {
		if _, err := settings.CheckValue(settings.KeySyslogServer, server); err != nil {
			// A server HOPS can't use: syslog is Off, and all of it goes with the server (decision 4; F3).
			c.note(Change{Kind: ChangeSettingDropped, Field: settings.KeySyslogServer, Old: server, Reason: reasonSyslogUnusable})
			syslogOn, server = false, ""
		}
	}
	for _, d := range settings.Definitions {
		raw, had := old[d.Key]
		col, hasCol := settingColumns[d.Key]
		if !had || !hasCol {
			continue
		}
		if d.Key == settings.KeySyslogServer && !syslogOn {
			if server != "" {
				c.note(Change{Kind: ChangeSettingDropped, Field: d.Key, Old: server, Reason: reasonSyslogOff})
			}
			continue
		}
		if contains(syslogRest, d.Key) && (!syslogOn || server == "") {
			if def, ok := oldDefault(c.d.Form, d.Key); !ok || !sameSetting(d, raw, def) {
				c.note(Change{Kind: ChangeSettingDropped, Field: d.Key, Old: raw, Reason: reasonSyslogOff})
			}
			continue
		}
		v, how := carrySetting(c.d.Form, d, raw)
		switch how {
		case carriedOldDefault:
			if def, _ := oldDefault(c.d.Form, d.Key); sameSetting(d, def, d.Default) {
				atDefault++
			} else {
				c.note(Change{Kind: ChangeSettingDefault, Field: d.Key, Old: def, New: d.Default})
			}
			continue
		case carriedOutOfRange:
			// Today's rule (Task 172): outside its range it follows the default, and that is said.
			c.note(Change{Kind: ChangeSettingDropped, Field: d.Key, Old: raw, Reason: reasonOutOfRange})
			continue
		case carriedUnreadable:
			c.note(Change{Kind: ChangeSettingDropped, Field: d.Key, Old: raw, Reason: reasonUnreadable})
			continue
		case carriedClamped:
			c.note(Change{Kind: ChangeSettingClamped, Field: d.Key, Old: raw, New: v})
		}
		arg, err := settingArg(d, v)
		if err != nil {
			c.note(Change{Kind: ChangeSettingDropped, Field: d.Key, Old: raw, Reason: reasonUnreadable})
			continue
		}
		if arg != nil {
			set[col] = arg
			if how == carriedKept {
				kept++
			}
		}
	}
	if err := c.backupCount(old, set); err != nil {
		return err
	}
	for _, k := range order {
		if _, known := definitionFor(k); known || retiredSettingLabels[k] != "" {
			continue
		}
		if k == testBuildHelpersAddress {
			c.note(Change{Kind: ChangeSettingDropped, Field: k, Reason: reasonTestBuildAddress})
			continue
		}
		c.note(Change{Kind: ChangeSettingDropped, Field: k, Old: old[k], Reason: reasonUnknownSetting})
	}
	for col, v := range set {
		if err := writeSetting(c.ctx, c.q, col, v); err != nil {
			return err
		}
	}
	if err := c.trustedProxies(old); err != nil {
		return err
	}
	if syslogOn && server != "" {
		if err := c.syslogCertificates(old); err != nil {
			return err
		}
	} else if strings.TrimSpace(old[settings.KeySyslogCertificate]) != "" {
		c.note(Change{Kind: ChangeSettingDropped, Field: settings.KeySyslogCertificate, Reason: reasonSyslogOff})
	}
	// The one settings line (owner, 2026-12-05, line 2: "Settings at default" and "left as they were" as one line,
	// information only): how many were at a default that hasn't changed, how many the admin had changed and were kept,
	// and whether other lines name settings (then it doesn't say "nothing changed" alone).
	if atDefault > 0 || kept > 0 {
		others := false
		for _, ch := range c.out.Changes {
			others = others || settingLineKinds[ch.Kind] // the upgrade adds any from the document (markOtherSettingLines)
		}
		c.note(Change{Kind: ChangeSettingsAtDefault, Count: atDefault, New: kept, Old: others})
	}
	return nil
}

// carried is what the upgrade makes of an old release's stored setting (carrySetting).
type carried int

const (
	carriedKept       carried = iota // today's check takes it as it is
	carriedOldDefault                // at its release's default: today's default (listed when that changed)
	carriedClamped                   // a number outside today's limits, brought inside them (listed)
	carriedOutOfRange                // a number outside its range that follows the default instead (listed)
	carriedUnreadable                // a value HOPS can't use: the default (listed)
)

// carrySetting is the one rule by which the upgrade carries an old release's stored value raw of d into today's
// settings: the value HOPS uses from then on, and how it got there. The upgrade's settings step (above) and
// SavedListen (where HOPS will listen, read before the upgrade) both go by it.
func carrySetting(form OldForm, d settings.Definition, raw string) (string, carried) {
	if def, ok := oldDefault(form, d.Key); ok && sameSetting(d, raw, def) {
		return d.Default, carriedOldDefault
	}
	v := strings.TrimSpace(raw)
	if d.Type == "log_level" {
		v = strings.ToLower(v) // the owner's answer: the log level in small letters
	}
	if checked, err := settings.CheckValue(d.Key, v); err == nil {
		return checked, carriedKept
	}
	// A number outside the limits; anything else HOPS can't use.
	if n, isNumber := oldNumber(d, v); isNumber {
		if d.Key == settings.KeyBackupCount {
			return d.Default, carriedOutOfRange
		}
		return strconv.Itoa(min(max(n, d.Min), d.Max)), carriedClamped
	}
	return d.Default, carriedUnreadable
}

// oldNumber is v as a whole number, when d is a number setting and v reads as one.
func oldNumber(d settings.Definition, v string) (int, bool) {
	switch d.Type {
	case "int", "duration_seconds", "duration_minutes", "duration_hours", "bytes":
		n, err := strconv.Atoi(v)
		return n, err == nil
	}
	return 0, false
}

// backupCount: 3.0 and 3.1's three backup settings → Number of backups kept, the number the old settings actually
// kept (owner, 2026-12-05: "what it actually had"; settings.OldBackupNumber, the one rule, shared with the old
// code's own move): one line says it all, with the number before and any keeping by age that has gone; the three
// old settings have no lines of their own. A 3.2 build's data that already has the number keeps it.
func (c *oldConv) backupCount(old map[string]string, set map[string]any) error {
	moved := false
	for _, k := range []string{oldKeyBackupKeepCount, oldKeyBackupKeepDays, oldKeyBackupMaxCount} {
		if _, ok := old[k]; ok {
			moved = true
		}
	}
	if !moved {
		return nil
	}
	c.out.BackupSettingsMoved = true
	d, _ := definitionFor(settings.KeyBackupCount)
	col := settingColumns[settings.KeyBackupCount]
	if _, chosen := old[settings.KeyBackupCount]; chosen {
		// The number in effect (the value set, else the default: never an older value that wasn't kept, review S12).
		n := fmt.Sprint(d.Default)
		if v, ok := set[col]; ok {
			n = fmt.Sprint(v)
		}
		c.note(Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, New: n, Old: n, Release: c.out.Release})
		return nil
	}
	keep, hadKeep := old[oldKeyBackupKeepCount]
	ceiling, hadMax := old[oldKeyBackupMaxCount]
	// Released data always reads (3.0 and 3.1 refused anything but a number from 3 to 100 kept, at most its "Never keep
	// more than"), so n is what it kept before (review L2: impossible cases are not worded).
	n, before, _ := settings.OldBackupNumber(keep, ceiling, hadKeep, hadMax, d.Min, d.Max)
	if strconv.Itoa(n) != strings.TrimSpace(fmt.Sprint(d.Default)) {
		set[col] = n
	}
	ch := Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, New: strconv.Itoa(n), Old: strconv.Itoa(before),
		Release: c.out.Release}
	if days, err := strconv.Atoi(strings.TrimSpace(old[oldKeyBackupKeepDays])); err == nil && days > 0 {
		ch.Count = days
	}
	c.note(ch)
	return nil
}

// trustedProxies: the old JSON list ("" and "[]" both none) → one row per network; one HOPS can't read, or
// the same network twice, is not kept (listed).
func (c *oldConv) trustedProxies(old map[string]string) error {
	raw := strings.TrimSpace(old[settings.KeyProxyTrustedCIDRs])
	if raw == "" || raw == "[]" {
		return nil
	}
	var list []string
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		c.note(Change{Kind: ChangeSettingDropped, Field: settings.KeyProxyTrustedCIDRs, Old: raw, Reason: reasonUnreadable})
		return nil
	}
	seen := map[netip.Prefix]string{}
	for _, cidr := range list {
		cidr = strings.TrimSpace(cidr)
		p, err := netip.ParsePrefix(cidr)
		if err != nil || len(cidr) < 3 || len(cidr) > 49 {
			c.note(Change{Kind: ChangeSettingDropped, Field: settings.KeyProxyTrustedCIDRs, Old: cidr, Reason: reasonUnreadable})
			continue
		}
		if first, dup := seen[p.Masked()]; dup {
			c.note(Change{Kind: ChangeSettingDropped, Field: settings.KeyProxyTrustedCIDRs, Old: cidr, New: first, Reason: reasonSameNetwork})
			continue
		}
		seen[p.Masked()] = cidr
		if _, err := c.q.ExecContext(c.ctx, `INSERT INTO trusted_proxies (cidr) VALUES (?)`, cidr); err != nil {
			return writeFailed("writing the trusted proxy "+trunc(cidr), err)
		}
	}
	return nil
}

// syslogCertificates: the pasted certificates → one row each, in their order; ones HOPS can't read are not
// kept (listed).
func (c *oldConv) syslogCertificates(old map[string]string) error {
	raw := strings.TrimSpace(old[settings.KeySyslogCertificate])
	if raw == "" {
		return nil
	}
	certs, err := syslogsend.ParseCerts(raw)
	if err != nil {
		c.note(Change{Kind: ChangeSettingDropped, Field: settings.KeySyslogCertificate, Reason: reasonUnreadable})
		return nil
	}
	for i, cert := range certs {
		if _, err := c.q.ExecContext(c.ctx, `INSERT INTO syslog_certificates (position, pem) VALUES (?, ?)`, i, pemOf(cert.Raw)); err != nil {
			return writeFailed("writing a syslog certificate", err)
		}
	}
	return nil
}

// oldMoment is an old stored moment (any text form HOPS wrote) in milliseconds.
func oldMoment(s string) (int64, bool) {
	t, ok := hopstime.Parse(s)
	if !ok || t.IsZero() {
		return 0, false
	}
	return t.UnixMilli(), true
}
