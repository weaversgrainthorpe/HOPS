package store

import (
	"database/sql"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// tryValue sets one column of the first row and rolls back; nil when accepted.
func tryValue(t *testing.T, db *sql.DB, table, col string, v any) error {
	t.Helper()
	return inRolledBack(t, db, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE "+table+" SET "+col+" = ? WHERE rowid = (SELECT min(rowid) FROM "+table+")", v)
		return err
	})
}

// checkLimits proves a column holds exactly what the setting's definition allows.
func checkLimits(t *testing.T, db *sql.DB, table, col string, d settings.Definition) {
	t.Helper()
	ok := func(v any) {
		if err := tryValue(t, db, table, col, v); err != nil {
			t.Errorf("%s.%s (setting %s) refuses %v: %v", table, col, d.Key, v, err)
		}
	}
	bad := func(v any) {
		err := tryValue(t, db, table, col, v)
		if err == nil || !strings.Contains(err.Error(), "CHECK constraint failed: "+table+"."+col+": ") {
			t.Errorf("%s.%s (setting %s) accepts %v (%v)", table, col, d.Key, v, err)
		}
	}
	switch d.Type {
	case "int", "duration_seconds", "duration_minutes", "duration_hours", "bytes":
		if d.Min == 0 && d.Max == 0 {
			t.Fatalf("setting %s has no limits to compare", d.Key)
		}
		ok(d.Min)
		ok(d.Max)
		bad(d.Min - 1)
		bad(d.Max + 1)
	case "bool":
		ok(0)
		ok(1)
		bad(2)
	case "enum", "log_level":
		for _, e := range d.Enum {
			ok(e)
		}
		bad("no-such-choice")
	case "host", "domain", "time_zone":
		ok("a")
		bad("")
	default:
		t.Errorf("setting %s has a type (%s) this test doesn't know", d.Key, d.Type)
	}
	ok(nil) // empty = the default (design §2.7)
}

func TestSettingsLimitsEqualTheDefinitions(t *testing.T) {
	db := seeded(t)
	cols := map[string]bool{}
	for _, c := range strings.Split(wantTables["settings"], ", ") {
		cols[strings.Fields(c)[0]] = true
	}
	n := 0
	for _, d := range settings.Definitions {
		col, ok := settingColumns[d.Key]
		if !ok {
			if why := settingsElsewhere[d.Key]; why == "" {
				t.Errorf("setting %s has neither a column nor a stated place", d.Key)
			}
			continue
		}
		if !cols[col] {
			t.Errorf("setting %s's column %s isn't in the settings table", d.Key, col)
			continue
		}
		n++
		checkLimits(t, db, "settings", col, d)
	}
	// 37 definitions: 34 columns; the trusted proxies, the other names and the syslog certificates are lists in their
	// own tables. (Syslog's On/Off is no setting: it is "a server is set", decision 4.)
	if n != 34 {
		t.Errorf("%d settings have a column, want 34 (the table's 35 less helpers_address)", n)
	}
	for _, k := range []string{settings.KeyProxyTrustedCIDRs, settings.KeySyslogCertificate, settings.KeyServerOtherNames} {
		if settingsElsewhere[k] == "" {
			t.Errorf("setting %s should say where it went instead of a column", k)
		}
	}
	// helpers_address has no definition (it is set by the helpers page): its own column, not empty.
	if err := tryValue(t, db, "settings", "helpers_address", ""); err == nil ||
		!strings.Contains(err.Error(), "settings.helpers_address: not empty") {
		t.Errorf("an empty helpers_address was accepted (%v)", err)
	}
}

func TestDashboardOverridesHaveTheGlobalLimits(t *testing.T) {
	db := seeded(t)
	for _, o := range dashboardOverrides {
		d, ok := definitionFor(o.key)
		if !ok {
			t.Fatalf("no definition %s", o.key)
		}
		checkLimits(t, db, "dashboards", o.col, d)
	}
	if len(dashboardOverrides) != 4 {
		t.Errorf("%d dashboard overrides built from definitions, want 4", len(dashboardOverrides))
	}
	// Decision 7: a dashboard only turns checks off, or follows the global setting.
	if err := tryValue(t, db, "dashboards", "status_checks_enabled", 0); err != nil {
		t.Errorf("a dashboard can't turn checks off: %v", err)
	}
	if err := tryValue(t, db, "dashboards", "status_checks_enabled", nil); err != nil {
		t.Errorf("a dashboard can't follow the global setting: %v", err)
	}
}

func TestSettingsTableRefusesADefinitionItDoesNotKnow(t *testing.T) {
	defs := append([]settings.Definition(nil), settings.Definitions...)
	defs = append(defs, settings.Definition{Key: "new.thing", Type: "int", Min: 1, Max: 9})
	if _, err := settingsTableFrom(defs); err == nil || !strings.Contains(err.Error(), "new.thing") {
		t.Errorf("a new setting with no column was built without a word: %v", err)
	}
	defs = append([]settings.Definition(nil), settings.Definitions...)
	for i := range defs {
		if defs[i].Key == settings.KeyServerPort {
			defs[i].Type = "colour"
		}
	}
	if _, err := settingsTableFrom(defs); err == nil || !strings.Contains(err.Error(), settings.KeyServerPort) {
		t.Errorf("a setting of a type the table can't hold was built without a word: %v", err)
	}
	defs = append([]settings.Definition(nil), settings.Definitions...)
	for i := range defs {
		if defs[i].Key == settings.KeyBackupCount {
			defs[i].Min, defs[i].Max = 0, 0
		}
	}
	if _, err := settingsTableFrom(defs); err == nil || !strings.Contains(err.Error(), settings.KeyBackupCount) {
		t.Errorf("a number setting with no limits was built without a word: %v", err)
	}
}

func TestSettingsRuleNamesTheLimit(t *testing.T) {
	// R2: a refused value says which setting and which rule.
	db := seeded(t)
	err := tryValue(t, db, "settings", "backup_count", 2)
	want := "settings.backup_count: from 3 to " + strconv.Itoa(1000)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got %v, want a refusal naming %q", err, want)
	}
}
