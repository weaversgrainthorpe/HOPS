//go:build dev

package status

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The look-only preview (any dev build without --status-loopback-only) runs on a copy of the owner's data: its status
// checks contact none of the sites in it,
// whatever the copy's Status checks setting says, and leave the copy's stored results alone. Nor does any other
// probe (the Inside HOPS check, Check all links now's) reach a site.
func TestLookOnly_ChecksNoSite(t *testing.T) {
	h := newHitCounter(t)
	c, db, _ := newTestChecker(t, configWith(h.srv.URL)) // the tile "on" is checked, status checks On
	storedResult(t, db, "off", "refused")                // an earlier result of a tile no longer checked: a pass would remove it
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
	if ids := cachedIDs(t, db); len(ids) != 1 || !ids["off"] {
		t.Errorf("the stored results changed: %v", ids)
	}
}

// The e2e's test server (--status-loopback-only) is look-only too, yet its status checks run (controller,
// 2026-12-14, Q1), and contact only this computer: a tile on 127.0.0.1 is probed and its result kept; a public name
// and another computer's address typed as numbers are never contacted, and say so (never silently nothing).
func TestLookOnly_TheTestServersChecksRunOnThisComputerOnly(t *testing.T) {
	oldLookup, oldOnly := devLookup, devThisComputerOnly
	t.Cleanup(func() { devLookup, devThisComputerOnly = oldLookup, oldOnly })
	OnlyLoopback()
	h := newHitCounter(t) // listens on 127.0.0.1
	c, db, _ := newTestChecker(t, `{"dashboards":[{"id":"d1","name":"D","path":"/d1","tabs":[{"groups":[{"entries":[
		{"id":"on","url":"`+h.srv.URL+`/on","statusCheck":{"enabled":true}},
		{"id":"name","url":"http://www.example.com/","statusCheck":{"enabled":true}},
		{"id":"other","url":"http://192.0.2.10/","statusCheck":{"enabled":true}}
	]}]}]}]}`)
	c.LookOnly()
	start := time.Now()
	c.checkAllEntries()

	if n := h.count("/on"); n != 1 {
		t.Errorf("the tile on this computer was asked %d times, want 1", n)
	}
	if o, _ := outcomeOf(t, db, "on"); o != store.OutcomeOK {
		t.Errorf("on: %q, want ok", o)
	}
	for _, id := range []string{"name", "other"} {
		if o, _ := outcomeOf(t, db, id); o != store.OutcomeUnknown {
			t.Errorf("%s: %q, want unknown (its badge points to Settings › Logs, which says why)", id, o)
		}
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the pass took %v: something waited on an address it must never contact", took)
	}
	if _, err := c.dial(context.Background(), "tcp", "192.0.2.10:80", 0); !errors.Is(err, errLoopbackOnly) {
		t.Errorf("dialling another computer: %v, want the this-computer-only refusal", err)
	}
}
