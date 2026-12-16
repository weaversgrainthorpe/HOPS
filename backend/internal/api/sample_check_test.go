package api

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/sampleplace"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The shipped Sample passes the one Sample check (store.SampleProblem): no notice.
func TestSample_PassesSaveChecks(t *testing.T) {
	r, _, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	if r.sampleErr != nil {
		t.Fatalf("start-up recorded a Sample problem: %v", r.sampleErr)
	}
	if _, ok := r.sampleNotice(); ok {
		t.Fatal("a valid Sample shows a notice")
	}
}

// brokenSample makes the built-in Sample one the store's save rules refuse (a dashboard name longer than a save takes)
// until the test ends.
func brokenSample(t *testing.T) {
	t.Helper()
	old := sampleplace.SampleConfig
	sampleplace.SampleConfig = strings.Replace(old, `"name": "Sample 3.2"`, `"name": "`+strings.Repeat("x", 300)+`"`, 1)
	if sampleplace.SampleConfig == old {
		t.Fatal("the Sample has no dashboard named Sample 3.2 to break")
	}
	t.Cleanup(func() { sampleplace.SampleConfig = old })
}

// A Sample a factory reset can't put back is never silent: a sticky warning notice on GET /api/config that says what
// really happens, and the reset is refused before anything is changed or a backup made (phase 3.12 b5g: one check).
func TestSampleProblem_StickyNotice(t *testing.T) {
	_, _, db := tablesInstall(t, "v2_basic.v31.json")
	brokenSample(t)
	r, h := restartRouterInDir(t, db, t.TempDir())
	if !errors.Is(r.sampleErr, store.ErrSampleBroken) {
		t.Fatalf("start-up's Sample check = %v; want the broken Sample", r.sampleErr)
	}
	n, ok := r.sampleNotice()
	// Review 3.6c list r7, R7-4: plain words, never the raw error (it is in HOPS's log: fix round 25), and where to report it.
	if want := `Factory reset can't be used in this build: the built-in Sample dashboards it puts back don't pass ` +
		`HOPS's own checks, so a factory reset refuses before changing anything. Your own dashboards and everything else ` +
		`are not affected. This is a fault in HOPS, not something you did: please report it in About HOPS (the ⓘ in ` +
		`the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).`; !ok || !n.Sticky || n.Level != "warning" || n.Text != want {
		t.Fatalf("sampleNotice = %+v, %v\nwant text %q", n, ok, want)
	}
	t.Logf("NOTICE the built-in Sample can't be put back: %s", n.Text)
	found := false
	for _, c := range r.tablesNoticeList(time.Now()) { // what the admin's config read carries (tablesNotices)
		found = found || c.ID == noticeSampleInvalid
	}
	if !found {
		t.Fatal("the Sample notice is not in the current notices")
	}
	c := newClient(t, h)
	before, backups := tablesDump(t, db), backupsMade(t, r)
	code, resp := c.do(http.MethodPost, "/api/config/reset", nil)
	if want := "Couldn't factory reset: the built-in Sample dashboards in this build can't be put back, so nothing " +
		"was reset."; code != http.StatusInternalServerError || !strings.HasPrefix(errText(resp), want) {
		t.Fatalf("reset with a broken Sample: %d %v; want %q", code, resp, want)
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a reset refused for the Sample changed something or made a backup")
	}
}

// A Sample check that couldn't be done says so, not that the Sample is broken.
func TestSampleCheckNotDone_StickyNotice(t *testing.T) {
	r, _, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	r.sampleErr = errors.New("out of memory")
	n, ok := r.sampleNotice()
	if want := `HOPS couldn't check its built-in Sample dashboards when it started, so a factory reset is refused ` +
		`until it can. Your own dashboards and everything else are not affected. To check again, restart HOPS ` +
		`(Settings › Global settings › Restart HOPS); if it keeps happening, please report it in About HOPS (the ⓘ in ` +
		`the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).`; !ok || !n.Sticky || n.Text != want || strings.Contains(n.Text, "memory") {
		t.Fatalf("sampleNotice = %+v, %v\nwant text %q", n, ok, want)
	}
}

// TestSaveChecksProblem_RefusesWhatASaveRefuses and TestSampleAddedBesideOldSample_PassesSaveChecks (the old
// configdoc walkers) are retired with the walkers (phase 3.12 b5g): the Sample is checked by its own put through the
// store's save rules (store TestABrokenSampleFailsTheOneSampleCheck), and the Sample put beside dashboards already
// there is store TestTheSampleIsAddedBesideDashboardsWithItsNames.

// The first 3.2 start couldn't add the sample: a sticky warning with the reason, never only the log.
func TestSampleAddProblem_StickyNotice(t *testing.T) {
	r, _, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	r.SetSampleAddProblem(nil)
	if _, ok := r.sampleAddNotice(); ok {
		t.Fatal("no failure shows a notice")
	}
	r.SetSampleAddProblem(errors.New("couldn't read your dashboards: disk on fire"))
	n, ok := r.sampleAddNotice()
	// Plain words on the page, the raw error only in the log (PW3-16).
	if !ok || !n.Sticky || n.Level != "warning" || strings.Contains(n.Text, "disk on fire") || !strings.Contains(n.Text, "Settings › Logs") || !strings.Contains(n.Text, "tries again") {
		t.Fatalf("sampleAddNotice = %+v, %v", n, ok)
	}
	found := false
	for _, c := range r.tablesNoticeList(time.Now()) { // what the admin's config read carries (tablesNotices)
		found = found || c.ID == noticeSampleAddFailed
	}
	if !found {
		t.Fatal("the failure notice is not in the current notices")
	}
}
