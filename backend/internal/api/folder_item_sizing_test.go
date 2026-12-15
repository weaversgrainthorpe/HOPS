package api

import (
	"fmt"
	"testing"
)

// A folder's itemSizing ("own": each item at its own size; "one": all at
// contentSize) and its 3 × 3 closed preview (minimisedIcon "contents9") save;
// any other itemSizing is refused by name with nothing stored; Discovery
// promote makes its folders "own" (a folder made in 3.2).

func TestPut_FolderItemSizingOwnOneSaved(t *testing.T) {
	for _, v := range []string{"own", "one"} {
		t.Run(v, func(t *testing.T) {
			router, db := setupOldHarnessForB5e(t)
			c := newClient(t, router)
			seedOldForB5e(t, db)
			d := v3BodyOldForB5e(t, c, "d1")
			f := firstFolder(d)
			f["itemSizing"] = v
			f["minimisedIcon"] = "contents9"
			if code, resp := v3PutOldForB5e(c, "d1", d, 1); code != 200 {
				t.Fatalf("save: %d %v", code, resp)
			}
			got := findNode(storedDashOldForB5e(t, db, "d1"), f["id"].(string))[0]
			if got["itemSizing"] != v || got["minimisedIcon"] != "contents9" {
				t.Errorf("stored itemSizing %v minimisedIcon %v, want %s and contents9", got["itemSizing"], got["minimisedIcon"], v)
			}
		})
	}
}

func TestPut_FolderItemSizingOtherValuesRefused(t *testing.T) {
	for _, bad := range []interface{}{"each", "", 2, "<b>"} {
		router, db := setupOldHarnessForB5e(t)
		c := newClient(t, router)
		seedOldForB5e(t, db)
		d := v3BodyOldForB5e(t, c, "d1")
		firstFolder(d)["itemSizing"] = bad
		before := storedRawOldForB5e(db)
		logs := problemLog(t)
		code, resp := v3PutOldForB5e(c, "d1", d, 1)
		if code != 400 {
			t.Fatalf("itemSizing %#v: code %d %v, want 400", bad, code, resp)
		}
		refusedByTheCheck(t, fmt.Sprintf("itemSizing %#v", bad), apiErrorText(resp), logs, "itemSizing")
		if storedRawOldForB5e(db) != before {
			t.Errorf("itemSizing %#v: a refused save changed the stored document", bad)
		}
	}
}
