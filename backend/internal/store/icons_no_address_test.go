package store

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"io/fs"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/builtinicons"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// No internet pictures, without exception (R1; owner 2026-12-16 "yes": the database itself refuses a web address
// in icons.builtin_key, as backgrounds' preset: rule already does). These tests write straight into the table, with
// no save check in front, so only the table's own rule stands between a web address and the icons list.

// TestIconsTableRefusesAWebAddress: a built-in icon's key holding a web address is refused by the database.
func TestIconsTableRefusesAWebAddress(t *testing.T) {
	db := created(t)
	const rule = "icons.builtin_key: a set and a name, with no slash or backslash, e.g. mdi:home"
	for _, key := range []string{
		"https://host/a.png", "http://x/y", "//host/a.png", "http:/a.png", "mdi:a/b",
		`http:\\host\a.png`, `mdi:a\b`, "data:image/png;base64,AAAA",
	} {
		_, err := db.Exec(`INSERT INTO icons (builtin_key, added_at) VALUES (?, 1)`, key)
		if err == nil {
			t.Errorf("the icons table took the built-in key %q: a web address must be refused by the database itself", key)
			continue
		}
		if !strings.Contains(err.Error(), rule) {
			t.Errorf("%q was refused, but not by the key's rule %q: %v", key, rule, err)
		}
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM icons`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("icons holds %d rows after the refused writes (err %v), want 0", n, err)
	}
}

// builtInIconKeys is every key icons.builtin_key may hold, read from what this HOPS ships: every name of every
// built-in icon set (aliases and hidden icons included: names.txt.gz, the one list BuiltInIcon checks a set key
// against), and app:<file> for every Dashboard Icon HOPS packages. Every key that reaches the table is checked by
// BuiltInIcon first (save, import, category edit, the upgrade's conversion), so this is the whole of it.
func builtInIconKeys(t *testing.T) []string {
	t.Helper()
	packed, err := os.ReadFile("../iconnames/names.txt.gz")
	if err != nil {
		t.Fatalf("reading the built-in icon names list: %v", err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	sc := bufio.NewScanner(zr)
	for sc.Scan() {
		if k := strings.TrimSpace(sc.Text()); k != "" {
			keys = append(keys, k)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	sets := len(keys)
	entries, err := fs.ReadDir(assets.DashboardIcons, "dashboard-icons")
	if err != nil {
		t.Fatalf("listing the Dashboard Icons: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			t.Fatalf("the Dashboard Icons hold a folder %q: an app icon's key would carry a slash", e.Name())
		}
		if file, ok := strings.CutSuffix(e.Name(), ".svg"); ok {
			keys = append(keys, appPrefix+file)
		}
	}
	// A set this small is a broken read, never the real catalogue (R2: zero from a normally full list).
	if sets < 20000 || len(keys)-sets < 2000 {
		t.Fatalf("read %d set icons and %d app icons: far fewer than HOPS ships", sets, len(keys)-sets)
	}
	return keys
}

// TestIconsTableTakesEveryBuiltInKey: the tightened rule still takes every key HOPS ships, and every key HOPS's own
// lists point at (its picks, its categories' icons, Discovery's detectors) is one of them.
func TestIconsTableTakesEveryBuiltInKey(t *testing.T) {
	keys := builtInIconKeys(t)
	have := make(map[string]bool, len(keys))
	for _, k := range keys {
		have[k] = true
	}
	pointed := map[string]string{}
	for _, p := range builtinicons.BuiltInIconPicks {
		pointed[p.Icon] = "HOPS's pick " + p.ID
	}
	for _, list := range CategoryLists {
		for _, c := range BuiltInCategories(list) {
			pointed[c.Icon] = list + " " + c.Key
		}
	}
	for _, d := range discovery.BuiltInDefinitions() {
		if d.Icon != "" {
			pointed[d.Icon] = "detector " + d.BuiltinKey
		}
	}
	var missing []string
	for k, from := range pointed {
		if !have[k] {
			missing = append(missing, from+": "+k)
		}
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Errorf("a built-in icon key HOPS points at isn't in the catalogue read here: %s", m)
	}

	db := created(t)
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	ins, err := tx.Prepare(`INSERT INTO icons (builtin_key, added_at) VALUES (?, 1)`)
	if err != nil {
		t.Fatal(err)
	}
	defer func(s *sql.Stmt) { _ = s.Close() }(ins)
	refused := 0
	for _, k := range keys {
		if strings.ContainsAny(k, `/\`) {
			t.Errorf("the built-in icon key %q holds a slash or backslash", k)
		}
		if _, err := ins.Exec(k); err != nil {
			if refused++; refused <= 10 {
				t.Errorf("the icons table refused the built-in key %q: %v", k, err)
			}
		}
	}
	if refused > 0 {
		t.Errorf("%d of %d built-in icon keys refused", refused, len(keys))
	}
	t.Logf("took all %d built-in icon keys; %d keys HOPS's own lists point at are among them", len(keys), len(pointed))
}
