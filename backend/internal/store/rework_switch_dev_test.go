//go:build dev

package store

import "testing"

// In a dev build the store's own tests check what a release does (the old files removed); the switch's part is
// checked here.
func init() { keepOldFiles = false }

// The batch-3 switch keeps the old files for the areas not yet switched (removed at phase 3.12): the conversion
// is the same, and nothing of the old data folder is removed.
func TestSwitchKeepsTheOldFiles(t *testing.T) {
	keepOldFiles = true
	defer func() { keepOldFiles = false }()
	shortBudget(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	res := in.mustUpgrade()
	if !res.Converted {
		t.Fatalf("%+v", res)
	}
	for _, rel := range []string{"icons/a.png", "backgrounds/b.jpg"} {
		if !in.exists(rel) {
			t.Fatalf("%s was removed", rel)
		}
	}
	// A later start keeps them too.
	if res, err := in.upgrade(); err != nil || res.Form != FormNew || !in.exists("icons/a.png") {
		t.Fatalf("%+v %v", res, err)
	}
}

// The switch's copy of the old database is HOPS's own file: an upgrade never lists it as one no released HOPS
// wrote (review 1, finding 10).
func TestSwitchCopyIsNeverListed(t *testing.T) {
	keepOldFiles = true
	defer func() { keepOldFiles = false }()
	shortBudget(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.put(SwitchCopy, []byte("SQLite format 3\x00a copy"))
	in.put(SwitchCopy+"-wal", []byte("its log"))
	if res := in.mustUpgrade(); !res.Converted {
		t.Fatalf("%+v", res)
	}
	listed := func(name string) int {
		var n int
		if err := in.db.QueryRow(`SELECT count(*) FROM upgrade_changes WHERE old_value LIKE '%' || ? || '%'`, name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if listed("notes.txt") == 0 { // the check can see a listed file
		t.Fatal("notes.txt isn't listed")
	}
	if n := listed(SwitchCopy); n != 0 {
		t.Fatalf("the switch's copy was listed %d times", n)
	}
}
