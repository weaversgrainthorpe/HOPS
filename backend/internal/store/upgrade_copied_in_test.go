package store

import (
	"context"
	"testing"
)

// Phase 3.9 b13c: the start-up upgrade's "Copied … into HOPS" counts as the import's does (recordPictures; tenet 12):
// each picture from another website the door really added, never one that was already an entry of the list. Two of
// your icons at two web addresses that serve the same picture are one icon in Settings › Icons (the second merged
// into the first), so they are one icon copied in, not two. (An icon whose site fails is removed in both runs: the
// list, which holds the count, is written only when a picture was removed.)
func TestUpgradeCountsOnlyPicturesItReallyCopiedIn(t *testing.T) {
	const removed = `INSERT INTO icons (id, name, icon, category_id, color, image_url, is_preset)
VALUES ('upload-5', 'Gone', '', 'containers', '', 'https://gone.example.com/fail.png', 0)`
	copiedIcons := func(extra ...string) int {
		t.Helper()
		in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json", append([]string{removed}, extra...)...)
		in.mustUpgrade()
		list, err := ListRemovals(context.Background(), in.db)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range list {
			if r.Event == "upgrade" {
				return r.CopiedIcons
			}
		}
		t.Fatalf("the upgrade recorded no list of pictures: %+v", list)
		return 0
	}
	base := copiedIcons()
	got := copiedIcons(`INSERT INTO icons (id, name, icon, category_id, color, image_url, is_preset)
VALUES ('upload-3', 'Same one', '', 'containers', '', 'https://one.example.com/same.png', 0),
       ('upload-4', 'Same two', '', 'containers', '', 'https://two.example.com/same.png', 0)`)
	if got != base+1 {
		t.Fatalf("the upgrade says %d icons copied in, want %d (%d, and 1 for the two addresses of one picture)", got, base+1, base)
	}
}
