package discovery

import (
	"slices"
	"strings"
	"testing"
)

// Task 161 (H2): a scan's warnings are saved with it, so its results page
// still says them after HOPS restarts (a new orchestrator over the same
// store); an older scan says its warnings may be missing; a warning that
// couldn't be saved, or saved warnings that can't be read, are said.
func TestScanWarningsKeptAfterRestart(t *testing.T) {
	o, store, svc := newLimitsOrchestrator(t)
	sc, err := store.CreateScan("w1", "192.0.2.0/24", "light", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetScanState(sc.ID, StateComplete, ""); err != nil {
		t.Fatal(err)
	}
	o.addWarning(sc.ID, "Apple TVs and printers may be missing.")
	o.addWarning(sc.ID, "Apple TVs and printers may be missing.") // once
	o.addWarningKind(sc.ID, WarningKindNamesMissing, "Some names may be missing.")

	restarted := NewOrchestrator(store, newRecordSink(), svc)
	t.Cleanup(restarted.Stop)
	sc, _ = store.GetScan(sc.ID)
	got := restarted.SavedWarnings(sc)
	if !slices.Equal(got.Warnings, []string{"Apple TVs and printers may be missing.", "Some names may be missing."}) {
		t.Errorf("after a restart: %q", got.Warnings)
	}
	// Fix round (I3, I4): the names flag is typed and kept; a scan whose
	// warnings are all here has no "not kept" note.
	if !got.NamesMissing || got.NotKept != "" {
		t.Errorf("after a restart: names missing %v, not kept %q", got.NamesMissing, got.NotKept)
	}

	// A scan made before warnings were kept: an information note, never one of its warnings.
	if _, err := store.db.Exec(`UPDATE scans SET keeps_warnings = 0 WHERE id = ?`, sc.ID); err != nil {
		t.Fatal(err)
	}
	sc, _ = store.GetScan(sc.ID)
	if got := restarted.SavedWarnings(sc); got.NotKept != "older" || len(got.Warnings) != 2 {
		t.Errorf("older scan: %+v", got)
	}
	// Not while it runs.
	sc.State = StateRunning
	if got := restarted.SavedWarnings(sc); got.NotKept != "" {
		t.Errorf("running: %+v", got)
	}

	// Deleted with the scan.
	if err := store.DeleteScan(sc.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM scan_warnings WHERE scan_id = ?`, sc.ID).Scan(&n); err != nil || n != 0 {
		t.Errorf("warnings left after delete: %d %v", n, err)
	}
}

func TestScanWarningsNotSavedSaid(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	sc, err := store.CreateScan("w2", "192.0.2.0/24", "light", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`DROP TABLE scan_warnings`); err != nil {
		t.Fatal(err)
	}
	o.addWarning(sc.ID, "Some names may be missing.")
	got := o.SavedWarnings(sc).Warnings
	joined := strings.Join(got, "\n")
	for _, want := range []string{"Some names may be missing.", WarningsNotSaved, "couldn't read the warnings saved with this scan"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings lack %q: %q", want, got)
		}
	}
	// Fix round (M-a): marked, so after a restart the page says some may be missing.
	sc, _ = store.GetScan(sc.ID)
	if sc.WarningsKept != WarningsKeptSomeLost {
		t.Errorf("keeps_warnings = %d, want %d", sc.WarningsKept, WarningsKeptSomeLost)
	}
	sc.State = StateComplete
	// Before a restart, WarningsNotSaved already says it: not said twice (N10).
	if v := o.SavedWarnings(sc); v.NotKept != "" {
		t.Errorf("before a restart: %+v", v)
	}
	restarted := NewOrchestrator(store, newRecordSink(), nil)
	t.Cleanup(restarted.Stop)
	if v := restarted.SavedWarnings(sc); v.NotKept != "some-lost" {
		t.Errorf("after a restart: %+v", v)
	}
}

// Task 161 (M3): a row whose saved changes or findings can't be read back
// says so (DetailsUnreadable), never quietly showing HOPS's suggestion; an
// empty value is a real "none".
func TestResultDetailsUnreadableSaid(t *testing.T) {
	_, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("d1", "192.0.2.0/24", "light", "", 0); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"ok", "bad-overrides", "bad-raw", "empty"} {
		if err := store.InsertResult(&Result{ID: id, ScanID: "d1", Host: "192.0.2.5", Port: 80, DetectorID: "core/http-fallback",
			Confidence: "medium", SuggestedURL: "http://192.0.2.5", CurateState: CuratePending,
			CurateOverrides: map[string]interface{}{"name": "Proxmox (main)"}}); err != nil {
			t.Fatal(err)
		}
	}
	for q, id := range map[string]string{
		`UPDATE scan_results SET curate_overrides = '{"name": "Prox' WHERE id = ?`:         "bad-overrides",
		`UPDATE scan_results SET raw_fingerprint = 'not json' WHERE id = ?`:                "bad-raw",
		`UPDATE scan_results SET raw_fingerprint = '', curate_overrides = '' WHERE id = ?`: "empty",
	} {
		if _, err := store.db.Exec(q, id); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := store.ListResultsSince("d1", "")
	if err != nil {
		t.Fatal(err)
	}
	// Fix round (M-d): each column has its own flag, so each is said in its own words.
	type flags struct{ overrides, found bool }
	got := map[string]flags{}
	for _, r := range rows {
		got[r.ID] = flags{r.OverridesUnreadable, r.FoundUnreadable}
	}
	want := map[string]flags{"ok": {}, "bad-overrides": {overrides: true}, "bad-raw": {found: true}, "empty": {}}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: unreadable %+v, want %+v", id, got[id], w)
		}
	}
}

// Task 161 (M6): a check whose progress can't be saved says so on its
// page, once, and still finishes.
func TestProgressNotSavedSaid(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{"public.example.com": {"203.0.113.5"}})
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.db.Exec(`CREATE TRIGGER no_progress BEFORE UPDATE OF progress_done ON scans BEGIN SELECT RAISE(FAIL, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	_, _, sc, _ := runFileCheckOn(t, o, store, []FileAddress{{Scheme: "https", Host: "public.example.com"}}, nil)
	want := strings.ReplaceAll(WarnProgressNotSaved, "this scan's", "this check's")
	n := 0
	for _, w := range o.Warnings(sc.ID) {
		if w == want {
			n++
		}
	}
	if n != 1 {
		t.Errorf("progress warning said %d times: %q", n, o.Warnings(sc.ID))
	}
	if sc.State != StateComplete {
		t.Errorf("state %s", sc.State)
	}
}

// Task 161 (L7): a scan that couldn't start, whose reason couldn't be saved
// as its error, says the reason as a warning.
func TestScanStartReasonSaidWhenNotSaved(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("bad", "not an address", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`CREATE TRIGGER no_state BEFORE UPDATE OF state ON scans BEGIN SELECT RAISE(FAIL, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	o.runScan("bad")
	if got := strings.Join(o.Warnings("bad"), "\n"); !strings.Contains(got, "HOPS couldn't start this scan: its addresses aren't ones HOPS can scan") {
		t.Errorf("warnings = %q", got)
	}
}

// Task 161 follow-up (N9): deleting a scan drops what HOPS held for it here:
// its warnings, their kinds and its "read failure logged" mark.
func TestClearWarningsDropsKindsAndLogMark(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	sc, err := store.CreateScan("w9", "192.0.2.0/24", "light", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	o.addWarningKind(sc.ID, WarningKindNamesMissing, "Some names may be missing.")
	if _, err := store.db.Exec(`DROP TABLE scan_warnings`); err != nil {
		t.Fatal(err)
	}
	o.SavedWarnings(sc) // the read fails: logged, and marked
	if _, ok := o.readFailLogged.Load(sc.ID); !ok {
		t.Fatalf("read failure not marked")
	}
	o.ClearWarnings(sc.ID)
	o.warningsMu.RLock()
	_, kinds := o.warningKinds[sc.ID]
	o.warningsMu.RUnlock()
	if _, logged := o.readFailLogged.Load(sc.ID); kinds || logged || len(o.Warnings(sc.ID)) != 0 {
		t.Errorf("left after clear: kinds %v, logged %v, warnings %q", kinds, logged, o.Warnings(sc.ID))
	}
}
