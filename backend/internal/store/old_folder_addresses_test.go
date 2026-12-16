package store

import (
	"strings"
	"testing"
)

// Task 3.12 b9: no data can carry an address of HOPS's old icons or backgrounds folders. Every place a dashboard,
// a tab, a folder, a tile, a category or a detector names a picture is a row of icons or backgrounds (a foreign key);
// such a row holds either HOPS's own copy (picture_sha256) or a built-in's key, and the database itself refuses an
// old-folder address as a key. The upgrade, an import and a restore all write through these tables, so whatever
// they bring in (TestOldTablesOfEachReleaseConvert, TestConvertPictures, the import and restore picture tests) can
// never leave an old-folder address behind; this test writes straight into the tables, with no save check in front.
func TestPictureTablesRefuseOldFolderAddresses(t *testing.T) {
	db := created(t)
	for _, c := range []struct{ table, rule string }{
		{"icons", "icons.builtin_key: a set and a name, with no slash or backslash, e.g. mdi:home"},
		{"backgrounds", "backgrounds.builtin_key: preset: and a name"},
	} {
		for _, key := range []string{"/icons/x.png", "/icons/upload-1.png", "/backgrounds/x.jpg", "icons/x.png",
			"backgrounds/x.jpg", "/icons/found-1a2b.png", "/backgrounds/addr-77.jpg"} {
			_, err := db.Exec(`INSERT INTO `+c.table+` (builtin_key, added_at) VALUES (?, 1)`, key)
			if err == nil {
				t.Errorf("the %s table took the key %q: an old-folder address must be refused by the database itself", c.table, key)
				continue
			}
			if !strings.Contains(err.Error(), c.rule) {
				t.Errorf("%s: %q was refused, but not by the key's rule %q: %v", c.table, key, c.rule, err)
			}
		}
	}
	if n := count(t, db, `SELECT (SELECT count(*) FROM icons) + (SELECT count(*) FROM backgrounds)`); n != 0 {
		t.Fatalf("%d rows after the refused writes, want 0", n)
	}
}
