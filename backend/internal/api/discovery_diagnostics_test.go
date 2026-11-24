package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Task 114: Diagnostics gives one scan's addresses left out (answered, but
// not with a web page): ?scan=<id>, else the newest scan's. Each has its
// address, port and reason. The scan's page gets their count. A list that
// can't be read is said, never sent as "none".
func TestDiagnosticsListsLeftOut(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	if _, err := r.discoveryStore.CreateScan("s1", "192.0.2.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE scans SET created_at = '2020-01-01T00:00:00Z' WHERE id = 's1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.discoveryStore.CreateScan("s2", "192.0.2.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	for _, l := range []*discovery.LeftOut{
		{ScanID: "s1", Host: "192.0.2.11", Port: 8000, URL: "http://192.0.2.11:8000", Reason: "Answered, but not with a web page (405 Method Not Allowed)"},
		{ScanID: "s2", Host: "192.0.2.12", Port: 9100, URL: "http://192.0.2.12:9100", Reason: "Answered with data, not a web page"},
		{ScanID: "s2", Host: "192.0.2.13", Port: 22, URL: "http://192.0.2.13:22", Reason: "The port is open, but it didn't answer as a web page"},
	} {
		if err := r.discoveryStore.InsertLeftOut(l); err != nil {
			t.Fatal(err)
		}
	}
	type diag struct {
		LeftOut      []discovery.LeftOut `json:"leftOut"`
		LeftOutScan  *discovery.Scan     `json:"leftOutScan"`
		LeftOutError string              `json:"leftOutError"`
	}
	get := func(path string) diag {
		t.Helper()
		w := c.do(http.MethodGet, path, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", path, w.Code, w.Body.String())
		}
		var d diag
		if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	// The newest scan by default.
	d := get("/api/discovery/diagnostics")
	if d.LeftOutScan == nil || d.LeftOutScan.ID != "s2" || len(d.LeftOut) != 2 || d.LeftOutError != "" {
		t.Fatalf("default = %+v", d)
	}
	// The scan asked for.
	d = get("/api/discovery/diagnostics?scan=s1")
	if d.LeftOutScan.ID != "s1" || len(d.LeftOut) != 1 || d.LeftOut[0].Port != 8000 || !strings.Contains(d.LeftOut[0].Reason, "405 Method Not Allowed") {
		t.Fatalf("s1 = %+v", d)
	}
	// A scan that is gone is said.
	d = get("/api/discovery/diagnostics?scan=gone")
	if d.LeftOut != nil || !strings.HasPrefix(d.LeftOutError, "That scan is no longer there") {
		t.Fatalf("gone = %+v", d)
	}
	// The scan's own page has the count.
	w := c.do(http.MethodGet, "/api/discovery/scans/s2", nil)
	var sc map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &sc)
	if sc["leftOutCount"] != float64(2) {
		t.Fatalf("scan page = %s", w.Body.String())
	}

	// The list can't be read: said, with no empty list sent, and no count.
	if _, err := db.Exec(`DROP TABLE scan_left_out`); err != nil {
		t.Fatal(err)
	}
	w = c.do(http.MethodGet, "/api/discovery/diagnostics", nil)
	var raw map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	if _, ok := raw["leftOut"]; ok || !strings.HasPrefix(raw["leftOutError"].(string), "Couldn't load the addresses that weren't listed") {
		t.Fatalf("unreadable list = %s", w.Body.String())
	}
	w = c.do(http.MethodGet, "/api/discovery/scans/s2", nil)
	sc = nil
	_ = json.Unmarshal(w.Body.Bytes(), &sc)
	if _, ok := sc["leftOutCount"]; ok || !strings.HasPrefix(sc["leftOutError"].(string), "Couldn't count the answers that weren't web pages") {
		t.Fatalf("unreadable count = %s", w.Body.String())
	}
}

// Task 116: Diagnostics says what the scan did with this computer's gateway,
// and the gateway's rows (results and Not listed) carry its note. A gateway
// record that can't be read is said, never left out quietly.
func TestDiagnosticsAndResultsShowGateway(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	st := r.discoveryStore
	if _, err := st.CreateScan("g1", "192.0.2.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	for _, res := range []*discovery.Result{
		{ID: "r1", ScanID: "g1", Host: "192.168.1.1", Port: 443, DetectorID: "core/http-fallback", Confidence: "medium", SuggestedName: "Router", SuggestedURL: "https://192.168.1.1", CurateState: discovery.CuratePending},
		{ID: "r2", ScanID: "g1", Host: "192.0.2.5", Port: 80, DetectorID: "core/http-fallback", Confidence: "medium", SuggestedName: "NAS", SuggestedURL: "http://192.0.2.5", CurateState: discovery.CuratePending},
	} {
		if err := st.InsertResult(res); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.InsertLeftOut(&discovery.LeftOut{ScanID: "g1", Host: "192.168.1.1", Port: 8080, Reason: "Answered with data, not a web page"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetScanGateway(&discovery.ScanGateway{ScanID: "g1", Address: "192.168.1.1", Kind: discovery.GatewayRouter, State: discovery.GatewayChecked, Answered: []int{443, 8080}}); err != nil {
		t.Fatal(err)
	}
	const note = "Your router (this computer's gateway)"

	w := c.do(http.MethodGet, "/api/discovery/diagnostics?scan=g1", nil)
	var d struct {
		Gateway *discovery.ScanGateway `json:"gateway"`
		LeftOut []discovery.LeftOut    `json:"leftOut"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.Gateway == nil || d.Gateway.Address != "192.168.1.1" || len(d.Gateway.Lines) == 0 ||
		d.Gateway.Lines[len(d.Gateway.Lines)-1] != "Ports that answered: 443 and 8080. Each web page is in the results; anything else is under Not listed, with why." {
		t.Fatalf("gateway = %s", w.Body.String())
	}
	if len(d.LeftOut) != 1 || d.LeftOut[0].GatewayNote != note {
		t.Fatalf("left out = %+v", d.LeftOut)
	}

	w = c.do(http.MethodGet, "/api/discovery/scans/g1", nil)
	var sc struct {
		Results  []discovery.Result `json:"results"`
		Warnings []string           `json:"warnings"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &sc); err != nil {
		t.Fatal(err)
	}
	for _, res := range sc.Results {
		want := ""
		if res.Host == "192.168.1.1" {
			want = note
		}
		if res.GatewayNote != want {
			t.Errorf("%s: note %q, want %q", res.Host, res.GatewayNote, want)
		}
	}

	// A scan with no record (a file check, or one from before 3.2): neither.
	if _, err := st.CreateScan("g0", "192.0.2.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	w = c.do(http.MethodGet, "/api/discovery/diagnostics?scan=g0", nil)
	var raw map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	if _, ok := raw["gateway"]; ok {
		t.Fatalf("g0 = %s", w.Body.String())
	}
	if _, ok := raw["gatewayError"]; ok {
		t.Fatalf("g0 = %s", w.Body.String())
	}
	// Task 161 (M4): why it has none, never blamed on an older version for a newer scan.
	gatewayMissing := func(id string) string {
		t.Helper()
		w := c.do(http.MethodGet, "/api/discovery/diagnostics?scan="+id, nil)
		var m map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		s, _ := m["gatewayMissing"].(string)
		return s
	}
	if got := gatewayMissing("g0"); !strings.HasPrefix(got, "This scan hasn't checked this computer's gateway yet") {
		t.Errorf("pending: %q", got)
	}
	if err := st.SetScanState("g0", discovery.StateComplete, ""); err != nil {
		t.Fatal(err)
	}
	if got := gatewayMissing("g0"); !strings.HasPrefix(got, "HOPS couldn't save what it found on this computer's gateway") {
		t.Errorf("complete, newer scan: %q", got)
	}
	if err := st.SetScanState("g0", discovery.StateFailed, "x"); err != nil {
		t.Fatal(err)
	}
	if got := gatewayMissing("g0"); !strings.HasPrefix(got, "This scan stopped before HOPS saved") {
		t.Errorf("failed: %q", got)
	}
	if _, err := db.Exec(`UPDATE scans SET keeps_warnings = 0 WHERE id = 'g0'`); err != nil {
		t.Fatal(err)
	}
	if got := gatewayMissing("g0"); !strings.Contains(got, "older versions of HOPS") {
		t.Errorf("older scan: %q", got)
	}

	// The record can't be read: said on both pages.
	if _, err := db.Exec(`DROP TABLE scan_gateway`); err != nil {
		t.Fatal(err)
	}
	w = c.do(http.MethodGet, "/api/discovery/diagnostics?scan=g1", nil)
	raw = nil
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	if e, _ := raw["gatewayError"].(string); !strings.HasPrefix(e, "Couldn't load what HOPS found on this computer's gateway") {
		t.Fatalf("unreadable = %s", w.Body.String())
	}
	w = c.do(http.MethodGet, "/api/discovery/scans/g1", nil)
	sc.Warnings = nil
	_ = json.Unmarshal(w.Body.Bytes(), &sc)
	if len(sc.Warnings) != 1 || !strings.Contains(sc.Warnings[0], "which of these addresses is this computer's gateway") {
		t.Fatalf("scan warnings = %q", sc.Warnings)
	}
}

// Task 116: the New scan page's count includes the gateway, so suggest-cidr
// says which it is; none found gives none (and a link-local one never).
func TestSuggestCIDRGivesGateway(t *testing.T) {
	c, r, _ := newFileSitesClient(t)
	get := func() map[string]interface{} {
		t.Helper()
		w := c.do(http.MethodGet, "/api/discovery/suggest-cidr", nil)
		var m map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return m
	}
	if m := get(); m["gateway"] != nil {
		t.Fatalf("no gateway = %v", m)
	}
	r.discoveryOrch.LookUpGatewayWith(func() (string, error) { return "192.168.1.1", nil })
	if m := get(); m["gateway"] != "192.168.1.1" || m["gatewayKind"] != "router" || m["gatewayUnknown"] != nil {
		t.Fatalf("gateway = %v", m)
	}
	// A public gateway is never checked, so never counted.
	r.discoveryOrch.LookUpGatewayWith(func() (string, error) { return "203.0.113.1", nil })
	if m := get(); m["gateway"] != nil {
		t.Fatalf("public = %v", m)
	}
	// Routes that can't be read: said.
	r.discoveryOrch.LookUpGatewayWith(func() (string, error) { return "", errors.New("permission denied") })
	if m := get(); m["gateway"] != nil || m["gatewayUnknown"] != true {
		t.Fatalf("unreadable = %v", m)
	}
	r.discoveryOrch.LookUpGatewayWith(func() (string, error) { return "169.254.0.1", nil })
	if m := get(); m["gateway"] != nil {
		t.Fatalf("link-local = %v", m)
	}
}

// Task 119: the machines a scan ran out of time on are named in its warning,
// and Diagnostics gives each slow machine's lines; unreadable is said.
func TestDiagnosticsAndResultsNameSlowMachines(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	st := r.discoveryStore
	if _, err := st.CreateScan("t1", "192.168.1.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	for _, h := range []*discovery.SlowHost{
		{ScanID: "t1", Host: "192.168.1.13", Hostname: "qnap.lan", OutOfTime: true, StoppedPorts: []int{8080}},
		{ScanID: "t1", Host: "192.168.1.8", OutOfTime: true},
		{ScanID: "t1", Host: "192.168.1.20", StoppedPorts: []int{80}},
	} {
		if err := st.SetSlowHost(h); err != nil {
			t.Fatal(err)
		}
	}
	w := c.do(http.MethodGet, "/api/discovery/diagnostics?scan=t1", nil)
	var d struct {
		SlowHosts []discovery.SlowHost `json:"slowHosts"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.SlowHosts) != 3 || d.SlowHosts[0].Host != "192.168.1.8" ||
		d.SlowHosts[1].Lines[0] != "192.168.1.13 (qnap.lan): HOPS ran out of time before every app check had run, so an app here may be listed under a general name." ||
		d.SlowHosts[1].Lines[1] != "Port 8080 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name." ||
		d.SlowHosts[2].Lines[0] != "192.168.1.20: Port 80 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name." {
		t.Fatalf("diagnostics = %s", w.Body.String())
	}

	w = c.do(http.MethodGet, "/api/discovery/scans/t1", nil)
	var sc struct {
		Warnings  []string `json:"warnings"`
		OutOfTime string   `json:"outOfTime"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &sc)
	// Its own field: the page adds the link to this scan's Diagnostics.
	want := "HOPS ran out of time checking 192.168.1.8 and 192.168.1.13, so it may not have recognised every app on them."
	if sc.OutOfTime != want || len(sc.Warnings) != 0 {
		t.Fatalf("outOfTime = %q, warnings = %q", sc.OutOfTime, sc.Warnings)
	}

	// Unreadable: said on both pages, never "none".
	if _, err := db.Exec(`DROP TABLE scan_slow_hosts`); err != nil {
		t.Fatal(err)
	}
	w = c.do(http.MethodGet, "/api/discovery/diagnostics?scan=t1", nil)
	var raw map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	if e, _ := raw["slowHostsError"].(string); !strings.HasPrefix(e, "Couldn't load the machines HOPS ran out of time on") {
		t.Fatalf("unreadable = %s", w.Body.String())
	}
	if _, ok := raw["slowHosts"]; ok {
		t.Fatalf("unreadable still lists = %s", w.Body.String())
	}
	w = c.do(http.MethodGet, "/api/discovery/scans/t1", nil)
	sc.Warnings, sc.OutOfTime = nil, ""
	_ = json.Unmarshal(w.Body.Bytes(), &sc)
	if len(sc.Warnings) != 1 || sc.Warnings[0] != discovery.WarnSlowHostsUnread || sc.OutOfTime != "" {
		t.Fatalf("scan warnings = %q", sc.Warnings)
	}
}

// Task 119: a scan or a file check that hasn't finished is never deleted
// (its worker is still writing rows): 409 with what to do; a finished one is.
func TestDeleteScanRefusesUnfinished(t *testing.T) {
	c, r, _ := newFileSitesClient(t)
	st := r.discoveryStore
	if _, err := st.CreateScan("p1", "192.168.1.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateScan("r1", "192.168.1.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateScan("f1", "from-file", discovery.IntensityFile, "", 0); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"r1", "f1"} {
		if err := st.SetScanState(id, discovery.StateRunning, ""); err != nil {
			t.Fatal(err)
		}
	}
	// The slot reserved with no worker started: each may be about to run.
	if !r.discoveryOrch.Reserve() {
		t.Fatal("reserve")
	}
	for id, want := range map[string]string{
		"p1": "This scan is still running. Cancel it first, then delete it.",
		"r1": "This scan is still running. Cancel it first, then delete it.",
		"f1": "This check is still running. Cancel it first, then delete it.",
	} {
		w := c.do(http.MethodDelete, "/api/discovery/scans/"+id, nil)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s, want 409 %q", id, w.Code, w.Body.String(), want)
		}
		if _, err := st.GetScan(id); err != nil {
			t.Errorf("%s was deleted: %v", id, err)
		}
	}
	r.discoveryOrch.Release()
	// With no worker, one left running isn't running: marked failed and deleted.
	w := c.do(http.MethodDelete, "/api/discovery/scans/r1", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("stuck: %d %s", w.Code, w.Body.String())
	}
	for _, state := range []string{discovery.StateComplete, discovery.StateCancelled, discovery.StateFailed, discovery.StatePromoted} {
		id := "done-" + state
		if _, err := st.CreateScan(id, "192.168.1.0/24", discovery.IntensityLight, "", 0); err != nil {
			t.Fatal(err)
		}
		if err := st.SetScanState(id, state, ""); err != nil {
			t.Fatal(err)
		}
		w := c.do(http.MethodDelete, "/api/discovery/scans/"+id, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", state, w.Code, w.Body.String())
		}
		if _, err := st.GetScan(id); err == nil {
			t.Fatalf("%s: not deleted", state)
		}
	}
}

// Task 119 fix round 1: Cancel says what really happened. A scan with no
// worker (left pending or running by a failed write or a restart) is marked
// failed with why, and can then be deleted; the list does the same, so it
// never shows one as running for ever.
func TestCancelSaysWhatHappened(t *testing.T) {
	c, r, _ := newFileSitesClient(t)
	st := r.discoveryStore
	cancel := func(id string) (int, map[string]string) {
		t.Helper()
		w := c.do(http.MethodPost, "/api/discovery/scans/"+id+"/cancel", nil)
		var out map[string]string
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if _, err := st.CreateScan("done", "192.168.1.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	_ = st.SetScanState("done", discovery.StateComplete, "")
	if code, out := cancel("done"); code != http.StatusOK || out["result"] != "finished" || out["message"] != "This scan had already finished, so there was nothing to cancel." {
		t.Fatalf("finished: %d %v", code, out)
	}

	// Left running with no worker.
	if _, err := st.CreateScan("stuck", "192.168.1.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	_ = st.SetScanState("stuck", discovery.StateRunning, "")
	if code, out := cancel("stuck"); code != http.StatusOK || out["result"] != "stopped" ||
		out["message"] != "HOPS had already stopped working on this scan, so it is marked as failed. You can delete it now." {
		t.Fatalf("stuck: %d %v", code, out)
	}
	sc, _ := st.GetScan("stuck")
	if sc.State != discovery.StateFailed || sc.ErrorMessage != discovery.StuckScanReason {
		t.Fatalf("stuck scan = %+v", sc)
	}
	if w := c.do(http.MethodDelete, "/api/discovery/scans/stuck", nil); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}

	// The list settles one left pending, so it doesn't show as running.
	if _, err := st.CreateScan("left", "from-file", discovery.IntensityFile, "", 0); err != nil {
		t.Fatal(err)
	}
	w := c.do(http.MethodGet, "/api/discovery/scans", nil)
	var list struct {
		Scans []discovery.Scan `json:"scans"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	for _, s := range list.Scans {
		if s.ID == "left" && (s.State != discovery.StateFailed || s.ErrorMessage != discovery.StuckScanReason) {
			t.Fatalf("listed = %+v", s)
		}
	}

	// Slot reserved, worker not yet started: not marked, and said.
	if _, err := st.CreateScan("starting", "192.168.1.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	if !r.discoveryOrch.Reserve() {
		t.Fatal("reserve")
	}
	defer r.discoveryOrch.Release()
	if code, out := cancel("starting"); code != http.StatusConflict || !strings.Contains(out["error"], "just starting") {
		t.Fatalf("starting: %d %v", code, out)
	}
	if sc, _ := st.GetScan("starting"); sc.State != discovery.StatePending {
		t.Fatalf("starting = %s", sc.State)
	}
}

// Task 119 fix round 2: a stuck scan's own page read marks it failed with
// why, as the list does, so it never shows as running for ever.
func TestGetScanSettlesAStuckScan(t *testing.T) {
	c, r, _ := newFileSitesClient(t)
	st := r.discoveryStore
	if _, err := st.CreateScan("lost", "192.168.1.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	_ = st.SetScanState("lost", discovery.StateRunning, "")
	w := c.do(http.MethodGet, "/api/discovery/scans/lost", nil)
	var out struct {
		Scan discovery.Scan `json:"scan"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out.Scan.State != discovery.StateFailed || out.Scan.ErrorMessage != discovery.StuckScanReason {
		t.Fatalf("scan = %+v", out.Scan)
	}
}
