//go:build dev

package status

import (
	"context"
	"testing"
)

// The look-only preview runs on a copy of the owner's data: its status checks contact none of the sites in it,
// whatever the copy's Status checks setting says, and leave the copy's stored results alone. Nor does any other
// probe (the Inside HOPS check, Check all links now's) reach a site.
func TestLookOnly_ChecksNoSite(t *testing.T) {
	h := newHitCounter(t)
	c, db, _ := newTestChecker(t, configWith(h.srv.URL)) // the tile "on" is checked, status checks On
	if _, err := db.Exec(`INSERT INTO status_cache (entry_id, status, detail) VALUES ('gone', 'down', 'old')`); err != nil {
		t.Fatal(err)
	}
	c.LookOnly()
	c.checkAllEntries()
	if v := c.CheckFrame(context.Background(), h.srv.URL+"/on", testHOPS); v.State != FrameUnknown || v.Reason != frameLookOnly {
		t.Errorf("Inside HOPS check: %+v", v)
	}
	if res := c.checkEntry(Entry{ID: "on", URL: h.srv.URL + "/on"}); res.status != "unknown" || res.shown != ShownLookOnly {
		t.Errorf("a probe: %+v", res)
	}
	if n := h.count("/on"); n != 0 {
		t.Errorf("the site was asked %d times in the preview", n)
	}
	if ids := cachedIDs(t, db); len(ids) != 1 || !ids["gone"] {
		t.Errorf("the stored results changed: %v", ids)
	}
}
