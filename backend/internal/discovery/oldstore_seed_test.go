package discovery

import (
	"encoding/json"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Test seeding of the old store (phase 3.7a, a9). Nothing in HOPS writes the old store's results, warnings,
// left-out addresses, slow machines or file entries any more (a scan writes the tables); its read side stays
// for the routes until 3.7b, so these tests put scans from before 3.7a into it the way it held them, to test
// those reads. They go with the old store in 3.7b.

// seedResult writes one old scan_results row as the old store held it.
func (s *Store) seedResult(r *Result) error {
	raw := []byte("{}")
	if r.RawFingerprint != nil {
		b, err := json.Marshal(r.RawFingerprint)
		if err != nil {
			return err
		}
		raw = b
	}
	overrides := []byte("{}")
	if r.CurateOverrides != nil {
		b, err := json.Marshal(r.CurateOverrides)
		if err != nil {
			return err
		}
		overrides = b
	}
	category := r.Category
	if category == "" {
		category = CategoryOther
	}
	domain := ""
	if r.DomainCheck != nil {
		b, err := json.Marshal(r.DomainCheck)
		if err != nil {
			return err
		}
		domain = string(b)
	}
	_, err := s.db.Exec(`INSERT INTO scan_results (id, scan_id, host, hostname, port, detector_id, confidence, category,
		suggested_name, suggested_icon, suggested_url, suggested_desc, raw_fingerprint, curate_state, curate_overrides,
		created_at, domain_check) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.ScanID, r.Host, r.Hostname, r.Port, r.DetectorID, r.Confidence, category,
		r.SuggestedName, r.SuggestedIcon, r.SuggestedURL, r.SuggestedDesc,
		string(raw), r.CurateState, string(overrides), hopstime.Stamp(time.Now()), domain)
	return err
}

// seedScanWarning writes one of an old scan's saved warnings.
func (s *Store) seedScanWarning(scanID, kind, msg string) error {
	_, err := s.db.Exec(`INSERT INTO scan_warnings (scan_id, seq, message, kind)
		VALUES (?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM scan_warnings WHERE scan_id = ?), ?, ?)`, scanID, scanID, msg, kind)
	return err
}

// seedLeftOut writes one address an old scan left out.
func (s *Store) seedLeftOut(l *LeftOut) error {
	if l.ID == "" {
		l.ID = newID()
	}
	_, err := s.db.Exec(`INSERT INTO scan_left_out (id, scan_id, host, hostname, port, url, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.ScanID, l.Host, l.Hostname, l.Port, l.URL, l.Reason, hopstime.Stamp(time.Now()))
	return err
}

// seedFileEntries writes an old file check's addresses in one group, in one transaction.
func (s *Store) seedFileEntries(scanID, group string, entries []FileEntry) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // #nosec G104 -- a no-op after Commit
	for i, e := range entries {
		if _, err := tx.Exec(`INSERT INTO scan_file_entries (scan_id, grp, seq, address, reason) VALUES (?, ?, ?, ?, ?)`,
			scanID, group, i, e.Address, e.Reason); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// seedSlowHost writes one of an old scan's slow machines.
func (s *Store) seedSlowHost(h *SlowHost) error {
	stopped, err := json.Marshal(nonNilInts(h.StoppedPorts))
	if err != nil {
		return err
	}
	yes := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	_, err = s.db.Exec(`INSERT INTO scan_slow_hosts (scan_id, host, hostname, out_of_time, before_ports, stopped_ports)
		VALUES (?, ?, ?, ?, ?, ?)`, h.ScanID, h.Host, h.Hostname, yes(h.OutOfTime), yes(h.BeforePorts), string(stopped))
	return err
}
