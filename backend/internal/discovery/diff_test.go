package discovery

import "testing"

// Names found by forward DNS all resolve to the same proxy address and port,
// so each is its own service: identical names in two scans are unchanged, not
// cross-compared against whichever name happened to come first.
func TestComputeDiffForwardNamesShareAProxy(t *testing.T) {
	fwd := func(id, name, label string) *Result {
		return &Result{ID: id, Host: "10.0.0.1", Hostname: name, Port: 443, DetectorID: "dns/forward", SuggestedName: label}
	}
	prev := []*Result{fwd("p1", "ha.example.test", "Home Assistant"), fwd("p2", "nas.example.test", "Nas"), fwd("p3", "old.example.test", "Old")}
	cur := []*Result{fwd("c1", "nas.example.test", "Nas"), fwd("c2", "ha.example.test", "Home Assistant"), fwd("c3", "new.example.test", "New")}

	states, _, gone := ComputeDiff(prev, cur)
	want := map[string]string{"c1": DiffUnchanged, "c2": DiffUnchanged, "c3": DiffNew}
	for id, st := range want {
		if states[id] != st {
			t.Errorf("%s: got %q, want %q", id, states[id], st)
		}
	}
	if len(gone) != 1 || gone[0].Hostname != "old.example.test" {
		t.Errorf("gone = %+v, want only old.example.test", gone)
	}
}

// A direct hit keeps host:port identity: a changed reverse-DNS name is not a
// new service.
func TestComputeDiffDirectHitIgnoresHostname(t *testing.T) {
	prev := []*Result{{ID: "p", Host: "10.0.0.5", Hostname: "a.lan", Port: 8080, DetectorID: "app/x", SuggestedName: "X"}}
	cur := []*Result{{ID: "c", Host: "10.0.0.5", Hostname: "b.lan", Port: 8080, DetectorID: "app/x", SuggestedName: "X"}}
	states, _, gone := ComputeDiff(prev, cur)
	if states["c"] != DiffUnchanged || len(gone) != 0 {
		t.Errorf("states=%v gone=%v, want unchanged and nothing gone", states, gone)
	}
}

// A file check's rows: /grafana and /pgadmin4 behind one proxy's host:port
// stay two rows, and the path is the identity (a detector naming the row
// doesn't change it).
func TestDiffFileRowsKeepPaths(t *testing.T) {
	row := func(id, path, det string) *Result {
		return &Result{ID: id, Host: "proxy.lan", Port: 443, DetectorID: det, SuggestedName: "Site",
			SuggestedURL: "https://proxy.lan" + path, RawFingerprint: map[string]interface{}{"source": "file"}}
	}
	prev := []*Result{row("p1", "/grafana/", FileSiteDetectorID), row("p2", "/old/", FileSiteDetectorID)}
	cur := []*Result{row("c1", "/grafana", FileSiteDetectorID), row("c2", "/pgadmin4/", "core/pgadmin")}
	states, _, gone := ComputeDiff(prev, cur)
	if states["c1"] != DiffUnchanged || states["c2"] != DiffNew {
		t.Errorf("states = %v, want c1 unchanged and c2 new", states)
	}
	if len(gone) != 1 || gone[0].SuggestedURL != "https://proxy.lan/old/" {
		t.Errorf("gone = %+v, want only /old/", gone)
	}
}

// The baseline of a file check is the previous file check, never a network
// scan made in between (and a network scan never compares with a file check).
func TestDiffFileVsFile(t *testing.T) {
	_, store, _ := newLimitsOrchestrator(t)
	mk := func(id, cidr, intensity, at string, rows ...*Result) {
		if _, err := store.CreateScan(id, cidr, intensity, "", "", 0); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec(`UPDATE scans SET created_at = ? WHERE id = ?`, at, id); err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			r.ScanID = id
			if err := store.InsertResult(r); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.SetScanState(id, StateComplete, ""); err != nil {
			t.Fatal(err)
		}
	}
	fileRow := func(id, path string) *Result {
		return &Result{ID: id, Host: "proxy.lan", Port: 443, DetectorID: FileSiteDetectorID, Confidence: ConfidenceMedium,
			SuggestedName: path, SuggestedURL: "https://proxy.lan" + path, CurateState: CuratePending,
			RawFingerprint: map[string]interface{}{"source": "file"}}
	}
	mk("f1", FileScanCIDR, IntensityFile, "2026-11-20T10:00:00Z", fileRow("f1a", "/grafana/"))
	mk("n1", "10.20.0.0/24", IntensityLight, "2026-11-20T11:00:00Z",
		&Result{ID: "n1a", Host: "10.20.0.5", Port: 80, DetectorID: "core/http-80", Confidence: "low", SuggestedName: "x", SuggestedURL: "http://10.20.0.5", CurateState: CuratePending})
	mk("f2", FileScanCIDR, IntensityFile, "2026-11-20T12:00:00Z", fileRow("f2a", "/grafana/"), fileRow("f2b", "/wiki/"))
	mk("n2", "10.20.0.0/24", IntensityLight, "2026-11-20T13:00:00Z")

	d, err := store.DiffFor("f2")
	if err != nil {
		t.Fatal(err)
	}
	if !d.Comparable || d.Baseline.ID != "f1" || d.Counts.New != 1 || d.Counts.Unchanged != 1 || d.Counts.Gone != 0 {
		t.Errorf("file diff = %+v (baseline %+v)", d.Counts, d.Baseline)
	}
	d, err = store.DiffFor("n2")
	if err != nil {
		t.Fatal(err)
	}
	if d.Baseline == nil || d.Baseline.ID != "n1" {
		t.Errorf("network baseline = %+v, want n1", d.Baseline)
	}
}

// A file check's gone row carries the full remembered address (with its path), so
// the page can tell two sites behind one proxy apart; other rows carry none.
func TestComputeDiffGoneFileRowCarriesItsAddress(t *testing.T) {
	file := func(id, addr, url string) *Result {
		return &Result{ID: id, Host: "10.0.0.1", Port: 443, DetectorID: FileSiteDetectorID, SuggestedURL: url,
			RawFingerprint: map[string]interface{}{"source": fileRowSource, "address": addr}}
	}
	prev := []*Result{
		file("p1", "proxy.lan/grafana", "https://proxy.lan/grafana/"),
		file("p2", "", "https://proxy.lan/old/"),
		{ID: "p3", Host: "10.0.0.9", Port: 80, DetectorID: "app/x", SuggestedURL: "http://10.0.0.9/"},
	}
	_, _, gone := ComputeDiff(prev, nil)
	if len(gone) != 3 {
		t.Fatalf("gone = %+v, want 3", gone)
	}
	want := []string{"proxy.lan/grafana", "https://proxy.lan/old/", ""}
	for i, w := range want {
		if gone[i].Address != w {
			t.Errorf("gone[%d].Address = %q, want %q", i, gone[i].Address, w)
		}
	}
}
