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
