package api

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
)

// A tile's or folder's description is capped at maxDescriptionRunes on save
// and import, refused with the item named. A description already stored over
// the cap (from before the cap) is kept while it is unchanged.

// seededFolderAndTile is d1's first folder and the first tile in it, as the tables send them (wireItemOfKind).
func seededFolderAndTile(d map[string]interface{}) (folder, tile map[string]interface{}) {
	return wireItemOfKind(d, "folder"), wireItemOfKind(d, "link")
}

// On the tables.
func TestSave_DescriptionCap(t *testing.T) {
	long := strings.Repeat("é", maxDescriptionRunes+1)
	atCap := strings.Repeat("é", maxDescriptionRunes)
	for _, kind := range []string{"tile", "folder"} {
		t.Run(kind, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			d := v3Body(t, c, "d1")
			folder, tile := seededFolderAndTile(d)
			item := tile
			if kind == "folder" {
				item = folder
			}
			before := tablesDump(t, db)
			item["description"] = long
			code, resp := v3Put(c, "d1", d, d["revision"])
			msg, _ := resp["error"].(string)
			if code != 400 || !strings.Contains(msg, "longer than "+counted.Text(maxDescriptionRunes)+" characters") ||
				!strings.Contains(msg, fmt.Sprintf("%q", item["name"])) {
				t.Fatalf("save with a %d-character description: %d %v, want 400 naming the %s", maxDescriptionRunes+1, code, resp, kind)
			}
			assertNothingChanged(t, db, before, "a description over the cap")
			item["description"] = atCap
			if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
				t.Fatalf("save at the cap: %d %v", code, resp)
			}
			if got := itemByID(v3Body(t, c, "d1"), item["id"].(string))["description"]; got != atCap {
				t.Errorf("the description at the cap was stored as %d characters", len([]rune(fmt.Sprint(got))))
			}
		})
	}
}

// Stored before the cap: still saves while unchanged; a new long one is refused. On the tables the long one is put
// in the store as an older HOPS could have left it.
func TestSave_DescriptionOverCapKeptWhileUnchanged(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	long := strings.Repeat("x", maxDescriptionRunes+10)
	if _, err := db.Exec(`UPDATE items SET description = ? WHERE id = 'e1'`, long); err != nil {
		t.Fatal(err)
	}
	d := v3Body(t, c, "d1")
	folder, _ := seededFolderAndTile(d)
	folder["name"] = "Renamed"
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("save keeping a stored long description: %d %v", code, resp)
	}
	if got := itemByID(v3Body(t, c, "d1"), "e1")["description"]; got != long {
		t.Error("the stored long description was not kept")
	}
	d = v3Body(t, c, "d1")
	folder, _ = seededFolderAndTile(d)
	folder["description"] = long + "!"
	before := tablesDump(t, db)
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 400 {
		t.Fatalf("save adding a new long description: %d %v, want 400", code, resp)
	}
	assertNothingChanged(t, db, before, "a new long description")
}

// On the tables (phase 3.9 b12v): refused whole, naming the dashboard and tile for a HOPS 2 file, with the limit;
// nothing changed and no backup kept.
func TestImport_DescriptionCap(t *testing.T) {
	long := strings.Repeat("x", maxDescriptionRunes+1)
	t.Run("v3", func(t *testing.T) { // an export of this HOPS (Task 3.12 b9c)
		r, router, db := tablesInstall(t, "v2_basic.v31.json")
		c := newClient(t, router)
		f := ownFileOf(t, v3CfgOf(t, "v2_basic.v31.json"))
		fileFirstFolder(t, f)["description"] = long
		importRefusedWithTables(t, r, c, db, fileBytes(t, f), "Couldn't import", "longer than "+counted.Text(maxDescriptionRunes)+" characters")
	})
	t.Run("v2", func(t *testing.T) {
		r, router, db := tablesInstall(t, "v2_basic.v31.json")
		c := newClient(t, router)
		d := v2Dash("a", "Alpha", "/alpha")
		g := d["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[0].(map[string]interface{})
		g["entries"].([]interface{})[0].(map[string]interface{})["description"] = long
		importRefusedWithTables(t, r, c, db, v2File(d), "Couldn't import", `"Alpha"`, `"Checked"`, "longer than "+counted.Text(maxDescriptionRunes)+" characters")
	})
}

// importRefusedWithTables is importRefusedWith on the tables: a 400 naming every want, from the preview too, the stored dashboards
// unchanged and no backup kept.
func importRefusedWithTables(t *testing.T, r *Router, c *apiClient, db *sql.DB, data []byte, wants ...string) {
	t.Helper()
	before, backups := tablesDump(t, db), backupsMade(t, r)
	for _, preview := range []bool{true, false} {
		fields := map[string]string{}
		if preview {
			fields["preview"] = "true"
		}
		code, resp := c.importFileWith(data, fields)
		msg, _ := resp["error"].(string)
		if code != 400 {
			t.Fatalf("import (preview %v): %d %v, want 400", preview, code, resp)
		}
		for _, w := range wants {
			if !strings.Contains(msg, w) {
				t.Errorf("error (preview %v) %q does not mention %s", preview, msg, w)
			}
		}
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Error("the stored dashboards changed or a backup was kept")
	}
}
