package api

import (
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Test seeding of the old discovery store (phase 3.7a, a9). Nothing in HOPS writes the old store's results,
// warnings, left-out addresses, gateway or slow machines any more (a scan writes the tables); the routes still
// read it until 3.7b, so these tests put scans from before 3.7a into it the way it held them, to test those
// routes. They go with the old routes in 3.7b.

// seedOldResult writes one old scan_results row as the old store held it.
func seedOldResult(db *sql.DB, r *discovery.Result) error {
	raw, overrides, domain := []byte("{}"), []byte("{}"), []byte{}
	var err error
	if r.RawFingerprint != nil {
		if raw, err = json.Marshal(r.RawFingerprint); err != nil {
			return err
		}
	}
	if r.CurateOverrides != nil {
		if overrides, err = json.Marshal(r.CurateOverrides); err != nil {
			return err
		}
	}
	if r.DomainCheck != nil {
		if domain, err = json.Marshal(r.DomainCheck); err != nil {
			return err
		}
	}
	category := r.Category
	if category == "" {
		category = discovery.CategoryOther
	}
	_, err = db.Exec(`INSERT INTO scan_results (id, scan_id, host, hostname, port, detector_id, confidence, category,
		suggested_name, suggested_icon, suggested_url, suggested_desc, raw_fingerprint, curate_state, curate_overrides,
		created_at, domain_check) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.ScanID, r.Host, r.Hostname, r.Port, r.DetectorID, r.Confidence, category,
		r.SuggestedName, r.SuggestedIcon, r.SuggestedURL, r.SuggestedDesc,
		string(raw), r.CurateState, string(overrides), hopstime.Stamp(time.Now()), string(domain))
	return err
}

// seedOldScanWarning writes one of an old scan's saved warnings.
func seedOldScanWarning(db *sql.DB, scanID, kind, msg string) error {
	_, err := db.Exec(`INSERT INTO scan_warnings (scan_id, seq, message, kind)
		VALUES (?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM scan_warnings WHERE scan_id = ?), ?, ?)`, scanID, scanID, msg, kind)
	return err
}

// seedOldLeftOut writes one address an old scan left out.
func seedOldLeftOut(db *sql.DB, l *discovery.LeftOut) error {
	if l.ID == "" {
		l.ID = discovery.NewID()
	}
	_, err := db.Exec(`INSERT INTO scan_left_out (id, scan_id, host, hostname, port, url, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.ScanID, l.Host, l.Hostname, l.Port, l.URL, l.Reason, hopstime.Stamp(time.Now()))
	return err
}

// seedOldGateway writes an old scan's gateway record.
func seedOldGateway(db *sql.DB, g *discovery.ScanGateway) error {
	answered, err := json.Marshal(append([]int{}, g.Answered...))
	if err != nil {
		return err
	}
	inRange := 0
	if g.InRange {
		inRange = 1
	}
	_, err = db.Exec(`INSERT INTO scan_gateway (scan_id, address, name, kind, state, problem, in_range, answered)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, g.ScanID, g.Address, g.Name, g.Kind, g.State, g.Problem, inRange, string(answered))
	return err
}

// seedOldSlowHost writes one of an old scan's slow machines.
func seedOldSlowHost(db *sql.DB, h *discovery.SlowHost) error {
	stopped, err := json.Marshal(append([]int{}, h.StoppedPorts...))
	if err != nil {
		return err
	}
	yes := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	_, err = db.Exec(`INSERT INTO scan_slow_hosts (scan_id, host, hostname, out_of_time, before_ports, stopped_ports)
		VALUES (?, ?, ?, ?, ?, ?)`, h.ScanID, h.Host, h.Hostname, yes(h.OutOfTime), yes(h.BeforePorts), string(stopped))
	return err
}

// seedOldCategory writes a category of yours into the old store's table, for the old Add's tests until phase 3.7b
// b18 (the categories' routes write the tables since b13, so no route writes the old one).
func seedOldCategory(t *testing.T, db *sql.DB, name, icon string) {
	t.Helper()
	if _, err := discovery.NewStore(db).CreateCategory(name, icon); err != nil {
		t.Fatal(err)
	}
}

// seedIconScan seeds a finished old scan with one result whose detector icon is icon (the old-store reads still in
// HOPS until phase 3.7b b20: the outside-pictures pass over old results' saved icons).
func seedIconScan(t *testing.T, db *sql.DB, icon string) (string, string) {
	t.Helper()
	st := discovery.NewStore(db)
	scanID, rid := "scan-icon-01", "result-icon-01"
	if _, err := st.CreateScan(scanID, "192.0.2.0/24", "light", "t", 1); err != nil {
		t.Fatal(err)
	}
	if err := seedOldResult(db, &discovery.Result{
		ID: rid, ScanID: scanID, Host: "192.0.2.30", Port: 8006, DetectorID: "core/proxmox",
		Confidence: "high", Category: discovery.CategoryOther, SuggestedName: "Proxmox",
		SuggestedIcon: icon, SuggestedURL: "https://192.0.2.30:8006/", CurateState: discovery.CuratePending,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetScanState(scanID, discovery.StateComplete, ""); err != nil {
		t.Fatal(err)
	}
	return scanID, rid
}
