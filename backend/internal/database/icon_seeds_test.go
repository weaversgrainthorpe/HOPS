package database

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/builtinicons"
)

// Every preset icon (and category icon) seeded from icon_seeds.go must exist in the
// bundled icon name lists, so a name that renders broken cannot ship.
func TestPresetSeedIconsExistInBundledNames(t *testing.T) {
	raw, err := os.ReadFile("../../../frontend/src/lib/icons/icon-names.ts")
	if err != nil {
		t.Fatalf("read icon-names.ts: %v", err)
	}
	src := string(raw)
	i := strings.Index(src, "ICON_NAME_LISTS = ")
	j := strings.LastIndex(src, ";")
	if i < 0 || j < i {
		t.Fatal("icon-names.ts: ICON_NAME_LISTS not found")
	}
	var lists map[string]map[string]string
	if err := json.Unmarshal([]byte(src[i+len("ICON_NAME_LISTS = "):j]), &lists); err != nil {
		t.Fatalf("parse icon-names.ts: %v", err)
	}
	known := map[string]bool{}
	for prefix, kinds := range lists {
		for _, joined := range kinds {
			for _, n := range strings.Split(joined, "\n") {
				known[prefix+":"+n] = true
			}
		}
	}
	if len(known) < 1000 {
		t.Fatalf("only %d icon names parsed; the file format changed?", len(known))
	}

	db := newSchemaDB(t)
	if err := seedIconData(db); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"icons", "icon_categories"} {
		rows, err := db.Query("SELECT id, icon FROM " + table + " WHERE is_preset = 1")
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for rows.Next() {
			var id, icon string
			if err := rows.Scan(&id, &icon); err != nil {
				t.Fatal(err)
			}
			n++
			if strings.Contains(icon, ":") && !known[icon] {
				t.Errorf("%s %q seeds icon %q, which is not in the bundled icon names", table, id, icon)
			}
		}
		rows.Close()
		if n == 0 {
			t.Errorf("no preset rows in %s", table)
		}
	}
}

func TestSeedRepairsBrokenVirtualServerIcon(t *testing.T) {
	db := newSchemaDB(t)
	if err := seedIconData(db); err != nil {
		t.Fatal(err)
	}
	db.Exec("UPDATE icons SET icon='mdi:virtual-server' WHERE id='virtualization-vm'")
	db.Exec("INSERT INTO icons (id, name, icon, category_id, is_preset) VALUES ('mine','Mine','mdi:virtual-server','virtualization',0)")
	if err := seedIconData(db); err != nil {
		t.Fatal(err)
	}
	var a, b string
	db.QueryRow("SELECT icon FROM icons WHERE id='virtualization-vm'").Scan(&a)
	db.QueryRow("SELECT icon FROM icons WHERE id='mine'").Scan(&b)
	if a != "mdi:monitor-multiple" || b != "mdi:virtual-server" {
		t.Fatalf("preset=%q user=%q", a, b)
	}
}

func TestSeedRepointsAliasIcons(t *testing.T) {
	db := newSchemaDB(t)
	if err := seedIconData(db); err != nil {
		t.Fatal(err)
	}
	db.Exec("UPDATE icons SET icon='mdi:workflow' WHERE id='automation-workflow'")
	db.Exec("UPDATE icon_categories SET icon='mdi:cloud-upload-outline' WHERE id=?", builtinicons.UploadsCategoryID)
	db.Exec("INSERT INTO icons (id, name, icon, category_id, is_preset) VALUES ('mine-wf','Mine','mdi:workflow','automation',0)")
	if err := seedIconData(db); err != nil {
		t.Fatal(err)
	}
	var a, b, c string
	db.QueryRow("SELECT icon FROM icons WHERE id='automation-workflow'").Scan(&a)
	db.QueryRow("SELECT icon FROM icon_categories WHERE id=?", builtinicons.UploadsCategoryID).Scan(&b)
	db.QueryRow("SELECT icon FROM icons WHERE id='mine-wf'").Scan(&c)
	if a != "mdi:sitemap" || b != "mdi:upload" || c != "mdi:workflow" {
		t.Fatalf("preset=%q uploads=%q user=%q", a, b, c)
	}
}

// 3.2: the built-in "found" category is called Discovered. A fresh database gets the new name, an
// install seeded with the old name is renamed, and a name changed any other way is left alone.
func TestSeedRenamesFoundCategoryToDiscovered(t *testing.T) {
	name := func(t *testing.T, db interface {
		QueryRow(string, ...any) *sql.Row
	}) string {
		t.Helper()
		var n string
		if err := db.QueryRow("SELECT name FROM icon_categories WHERE id=?", builtinicons.FoundIconsCategoryID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	t.Run("fresh", func(t *testing.T) {
		db := newSchemaDB(t)
		if err := seedIconData(db); err != nil {
			t.Fatal(err)
		}
		if n := name(t, db); n != "Discovered" {
			t.Fatalf("fresh name %q", n)
		}
	})
	t.Run("old name", func(t *testing.T) {
		db := newSchemaDB(t)
		if _, err := db.Exec("UPDATE icon_categories SET name='Found on your network', is_preset=1 WHERE id=?", builtinicons.FoundIconsCategoryID); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ { // idempotent: a second start changes nothing
			if err := seedIconData(db); err != nil {
				t.Fatal(err)
			}
			if n := name(t, db); n != "Discovered" {
				t.Fatalf("start %d: name %q", i+1, n)
			}
		}
	})
	t.Run("changed name", func(t *testing.T) {
		db := newSchemaDB(t)
		if _, err := db.Exec("UPDATE icon_categories SET name='My network finds', is_preset=1 WHERE id=?", builtinicons.FoundIconsCategoryID); err != nil {
			t.Fatal(err)
		}
		if err := seedIconData(db); err != nil {
			t.Fatal(err)
		}
		if n := name(t, db); n != "My network finds" {
			t.Fatalf("changed name became %q", n)
		}
	})
	t.Run("your own category is already called Discovered", func(t *testing.T) {
		db := newSchemaDB(t)
		if _, err := db.Exec("UPDATE icon_categories SET name='Found on your network', is_preset=1 WHERE id=?", builtinicons.FoundIconsCategoryID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('mine-d', 'discovered', 'mdi:folder', 30, 0)"); err != nil {
			t.Fatal(err)
		}
		var logs strings.Builder
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		defer slog.SetDefault(prev)
		if err := seedIconData(db); err != nil {
			t.Fatal(err)
		}
		if n := name(t, db); n != "Found on your network" {
			t.Fatalf("the built-in became %q next to your own Discovered", n)
		}
		var dupes int
		db.QueryRow("SELECT COUNT(*) FROM icon_categories WHERE lower(name) = 'discovered'").Scan(&dupes)
		if dupes != 1 {
			t.Fatalf("%d categories called Discovered", dupes)
		}
		if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "taken_by=discovered") {
			t.Fatalf("no warning naming the category: %q", logs.String())
		}
	})
	t.Run("not built in", func(t *testing.T) {
		db := newSchemaDB(t)
		if _, err := db.Exec("UPDATE icon_categories SET name='Found on your network', is_preset=0 WHERE id=?", builtinicons.FoundIconsCategoryID); err != nil {
			t.Fatal(err)
		}
		if err := seedIconData(db); err != nil {
			t.Fatal(err)
		}
		if n := name(t, db); n != "Found on your network" {
			t.Fatalf("a non-preset row was renamed to %q", n)
		}
	})
}
