package discovery

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Store wraps the SQLite read/write helpers for scans and scan_results.
// Methods are kept narrowly task-specific — there's no general-purpose
// query interface here, just the operations the orchestrator and API
// actually need.
type Store struct {
	db *sql.DB
	// catMu: a category delete (Lock) never interleaves with a save that
	// checked its category was there (RLock), so no save lands in a
	// category deleted under it.
	catMu sync.RWMutex
}

// NewStore constructs a Store. Caller owns the *sql.DB lifecycle.
func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

// CreateScan inserts a new scan row in StatePending and returns the
// hydrated Scan. Caller supplies the ID (UUID-shaped string) so the API
// layer can return it without an extra round-trip. A new scan has no home
// domain (internal_domain stays empty): only scans from before Task 110 have one.
// It has no Your domain either; CreateScanWithDomain gives a network scan one.
func (s *Store) CreateScan(id, cidr, intensity, label string, createdBy int) (*Scan, error) {
	return s.CreateScanWithDomain(id, cidr, intensity, label, "", createdBy)
}

// CreateScanWithDomain is CreateScan for a network scan typed on the New scan
// page: domain is its Your domain (Task 140), already checked by the caller,
// "" for none. The scan keeps it (domain_links), and runScan tries each named
// machine's link on it, never on any other value.
func (s *Store) CreateScanWithDomain(id, cidr, intensity, label, domain string, createdBy int) (*Scan, error) {
	now := hopstime.Stamp(time.Now())
	_, err := s.db.Exec(`
		INSERT INTO scans (id, created_at, created_by, cidr, intensity, state, label, domain_links, keeps_warnings)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)
	`, id, now, nullableInt(createdBy), cidr, intensity, StatePending, label, domain)
	if err != nil {
		return nil, fmt.Errorf("create scan: %w", err)
	}
	return s.GetScan(id)
}

// AddScanWarning saves one of a scan's warnings with it (Task 161), once,
// with its kind ("" for most).
func (s *Store) AddScanWarning(scanID, kind, msg string) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO scan_warnings (scan_id, seq, message, kind)
		VALUES (?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM scan_warnings WHERE scan_id = ?), ?, ?)`, scanID, scanID, msg, kind)
	return err
}

// MarkWarningsLost records that one of a scan's warnings couldn't be saved,
// so after a restart its page says some may be missing (fix round, M-a).
func (s *Store) MarkWarningsLost(scanID string) error {
	_, err := s.db.Exec(`UPDATE scans SET keeps_warnings = ? WHERE id = ?`, WarningsKeptSomeLost, scanID)
	return err
}

// ScanWarningKinds is the kinds of a scan's saved warnings.
func (s *Store) ScanWarningKinds(scanID string) (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT DISTINCT kind FROM scan_warnings WHERE scan_id = ? AND kind != ''`, scanID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

// ScanWarnings is a scan's saved warnings, in the order they were raised.
func (s *Store) ScanWarnings(scanID string) ([]string, error) {
	rows, err := s.db.Query(`SELECT message FROM scan_warnings WHERE scan_id = ? ORDER BY seq`, scanID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// nullableInt returns nil if v == 0 so the created_by foreign key stores
// NULL rather than an invalid user reference.
func nullableInt(v int) interface{} {
	if v == 0 {
		return nil
	}
	return v
}

// GetScan loads a scan header by ID. Returns sql.ErrNoRows if not found.
func (s *Store) GetScan(id string) (*Scan, error) {
	var sc Scan
	var createdBy sql.NullInt64
	var startedAt, finishedAt sql.NullString
	err := s.db.QueryRow(`
		SELECT id, created_at, created_by, cidr, intensity, state,
		       progress_total, progress_done, started_at, finished_at,
		       error_message, label, internal_domain, domain_links, keeps_warnings
		FROM scans WHERE id = ?
	`, id).Scan(
		&sc.ID, &sc.CreatedAt, &createdBy, &sc.CIDR, &sc.Intensity, &sc.State,
		&sc.ProgressTotal, &sc.ProgressDone, &startedAt, &finishedAt,
		&sc.ErrorMessage, &sc.Label, &sc.InternalDomain, &sc.DomainLinks, &sc.WarningsKept,
	)
	if err != nil {
		return nil, err
	}
	if createdBy.Valid {
		sc.CreatedBy = int(createdBy.Int64)
	}
	if startedAt.Valid {
		sc.StartedAt = startedAt.String
	}
	if finishedAt.Valid {
		sc.FinishedAt = finishedAt.String
	}
	return &sc, nil
}

// ListScans returns every scan, newest first. Phase 1 has no pagination
// — homelabs won't accumulate thousands of drafts.
func (s *Store) ListScans() ([]*Scan, error) {
	rows, err := s.db.Query(`
		SELECT id, created_at, created_by, cidr, intensity, state,
		       progress_total, progress_done, started_at, finished_at,
		       error_message, label, internal_domain, domain_links, keeps_warnings
		FROM scans ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []*Scan{}
	for rows.Next() {
		var sc Scan
		var createdBy sql.NullInt64
		var startedAt, finishedAt sql.NullString
		if err := rows.Scan(
			&sc.ID, &sc.CreatedAt, &createdBy, &sc.CIDR, &sc.Intensity, &sc.State,
			&sc.ProgressTotal, &sc.ProgressDone, &startedAt, &finishedAt,
			&sc.ErrorMessage, &sc.Label, &sc.InternalDomain, &sc.DomainLinks, &sc.WarningsKept,
		); err != nil {
			return nil, err
		}
		if createdBy.Valid {
			sc.CreatedBy = int(createdBy.Int64)
		}
		if startedAt.Valid {
			sc.StartedAt = startedAt.String
		}
		if finishedAt.Valid {
			sc.FinishedAt = finishedAt.String
		}
		out = append(out, &sc)
	}
	return out, rows.Err()
}

// DeleteScan removes a scan, its results and the addresses it left out (FK cascade).
func (s *Store) DeleteScan(id string) error {
	// The replaced-results record goes too, by hand: it must not outlive
	// its scan even where foreign keys are not enforced.
	if _, err := s.db.Exec("DELETE FROM scan_replaced_results WHERE scan_id = ?", id); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM scan_left_out WHERE scan_id = ?", id); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM scan_gateway WHERE scan_id = ?", id); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM scan_slow_hosts WHERE scan_id = ?", id); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM scan_file_check WHERE scan_id = ?", id); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM scan_warnings WHERE scan_id = ?", id); err != nil {
		return err
	}
	if err := s.deleteFileEntries(id); err != nil {
		return err
	}
	_, err := s.db.Exec("DELETE FROM scans WHERE id = ?", id)
	return err
}

// deleteFileEntries deletes a file check's groups (secure_delete is on from
// Initialize, so the names, public sites among them, are overwritten), then
// empties the journal so no older copy of them stays readable there. A busy
// journal is only logged: a later checkpoint or a restart empties it.
func (s *Store) deleteFileEntries(id string) error {
	res, err := s.db.Exec("DELETE FROM scan_file_entries WHERE scan_id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	var busy, logPages, done int
	if err := s.db.QueryRow(`PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logPages, &done); err != nil || busy != 0 {
		slog.Warn("discovery: couldn't empty the journal after deleting a file check's names", "component", "discovery", "scan_id", id, "busy", busy, "error", err)
	}
	return nil
}

// FailIfUnfinished marks a scan failed with reason only if it is still
// pending or running, and reports whether it did (Task 119: a scan that
// finished meanwhile is never overwritten).
func (s *Store) FailIfUnfinished(id, reason string) (bool, error) {
	res, err := s.db.Exec(`UPDATE scans SET state = ?, finished_at = ?, error_message = ?
		WHERE id = ? AND state IN (?, ?)`,
		StateFailed, hopstime.Stamp(time.Now()), reason, id, StatePending, StateRunning)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// SetScanState transitions a scan to a new state and stamps timestamps /
// error message as appropriate. Called from the orchestrator on
// running/complete/cancelled/failed transitions and from the API on
// cancel and promote.
func (s *Store) SetScanState(id, state, errorMessage string) error {
	now := hopstime.Stamp(time.Now())
	switch state {
	case StateRunning:
		_, err := s.db.Exec(
			`UPDATE scans SET state = ?, started_at = ? WHERE id = ?`,
			state, now, id,
		)
		return err
	case StateComplete, StateCancelled, StateFailed, StatePromoted:
		_, err := s.db.Exec(
			`UPDATE scans SET state = ?, finished_at = ?, error_message = ? WHERE id = ?`,
			state, now, errorMessage, id,
		)
		return err
	default:
		_, err := s.db.Exec(`UPDATE scans SET state = ? WHERE id = ?`, state, id)
		return err
	}
}

// UpdateScanProgress overwrites the progress counters. Called from the
// orchestrator after each host finishes probing.
func (s *Store) UpdateScanProgress(id string, done, total int) error {
	_, err := s.db.Exec(
		`UPDATE scans SET progress_done = ?, progress_total = ? WHERE id = ?`,
		done, total, id,
	)
	return err
}

// InsertResult writes one scan_result row. Called from the orchestrator
// for every detector emit.
func (s *Store) InsertResult(r *Result) error { return insertResult(s.db, r) }

// execer is a *sql.DB or a *sql.Tx.
type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
}

// GetResultTx is GetResult inside the caller's transaction.
func (s *Store) GetResultTx(tx *sql.Tx, scanID, resultID string) (*Result, error) {
	return getResult(tx, scanID, resultID)
}

func insertResult(q execer, r *Result) error {
	raw := []byte("{}")
	if r.RawFingerprint != nil {
		if b, err := json.Marshal(r.RawFingerprint); err == nil {
			raw = b
		}
	}
	overrides := []byte("{}")
	if r.CurateOverrides != nil {
		if b, err := json.Marshal(r.CurateOverrides); err == nil {
			overrides = b
		}
	}
	category := r.Category
	if category == "" {
		category = CategoryOther
	}
	domain := ""
	if r.DomainCheck != nil {
		b, err := json.Marshal(r.DomainCheck)
		if err != nil {
			return fmt.Errorf("domain check: %w", err)
		}
		domain = string(b)
	}
	now := hopstime.Stamp(time.Now())
	_, err := q.Exec(`
		INSERT INTO scan_results (
			id, scan_id, host, hostname, port, detector_id, confidence, category,
			suggested_name, suggested_icon, suggested_url, suggested_desc,
			raw_fingerprint, curate_state, curate_overrides, created_at, domain_check
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		r.ID, r.ScanID, r.Host, r.Hostname, r.Port, r.DetectorID, r.Confidence, category,
		r.SuggestedName, r.SuggestedIcon, r.SuggestedURL, r.SuggestedDesc,
		string(raw), r.CurateState, string(overrides), now, domain,
	)
	return err
}

// resultColumns are the columns every read of a result selects, in the
// order scanResult reads them.
const resultColumns = `id, scan_id, host, hostname, port, detector_id, confidence, category,
		       suggested_name, suggested_icon, suggested_url, suggested_desc,
		       raw_fingerprint, curate_state, curate_overrides, created_at, domain_check`

// rowScanner is a *sql.Row or *sql.Rows.
type rowScanner interface{ Scan(dest ...any) error }

// scanResult reads one row of resultColumns.
func scanResult(sc rowScanner) (*Result, error) {
	r := &Result{}
	var raw, overrides, domain string
	if err := sc.Scan(
		&r.ID, &r.ScanID, &r.Host, &r.Hostname, &r.Port, &r.DetectorID, &r.Confidence, &r.Category,
		&r.SuggestedName, &r.SuggestedIcon, &r.SuggestedURL, &r.SuggestedDesc,
		&raw, &r.CurateState, &overrides, &r.CreatedAt, &domain,
	); err != nil {
		return nil, err
	}
	// Task 161: a saved value that can't be read is said on the row (an
	// empty one is a real "none").
	for _, f := range []struct {
		name, text string
		into       any
		flag       *bool
	}{{"raw_fingerprint", raw, &r.RawFingerprint, &r.FoundUnreadable}, {"curate_overrides", overrides, &r.CurateOverrides, &r.OverridesUnreadable}} {
		if f.text == "" {
			continue
		}
		if err := json.Unmarshal([]byte(f.text), f.into); err != nil {
			slog.Error("discovery: couldn't read a row's saved details", "component", "discovery", "result_id", r.ID, "column", f.name, "error", err)
			*f.flag = true
		}
	}
	if domain != "" {
		dc := &DomainCheck{}
		if err := json.Unmarshal([]byte(domain), dc); err != nil {
			// Never dropped quietly: the row says its check couldn't be read.
			dc = &DomainCheck{Outcome: DomainUnreadable}
		}
		r.DomainCheck = dc
	}
	return r, nil
}

// ReviseResultDomain changes a saved row's link and its domain check (a name
// found shared after the row was saved). A row already added as a tile is
// left as it is; changed reports whether the row was revised.
func (s *Store) ReviseResultDomain(scanID, resultID, link string, dc *DomainCheck) (changed bool, err error) {
	b, err := json.Marshal(dc)
	if err != nil {
		return false, err
	}
	res, err := s.db.Exec(`UPDATE scan_results SET suggested_url = ?, domain_check = ? WHERE id = ? AND scan_id = ? AND curate_state != ?`,
		link, string(b), resultID, scanID, CuratePromoted)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// MarkResultDomain changes only a saved row's domain check (also on a row
// already added as a tile).
func (s *Store) MarkResultDomain(scanID, resultID string, dc *DomainCheck) error {
	b, err := json.Marshal(dc)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE scan_results SET domain_check = ? WHERE id = ? AND scan_id = ?`, string(b), resultID, scanID)
	return err
}

// ListResults returns every result for a scan, ordered by host then
// port. The host sort is *numeric* (172.16.0.2 before 172.16.0.100) not
// lexicographic, which SQLite would otherwise give us — IPs are
// dotted-quads, sorting by the natural integer value matches what an
// admin reading a /24 list expects to see.
func (s *Store) ListResults(scanID string) ([]*Result, error) {
	return s.ListResultsSince(scanID, "")
}

// ListResultsSince returns scan_results filtered to rows whose
// created_at is at or after `since` (RFC3339). Pass an empty string to
// fetch all results (the call site that maps to `ListResults`).
// Inclusive on purpose: created_at has one-second resolution, so a row
// written later in the cursor's own second must still be returned. The
// client merges by id, so the rows it already has are simply skipped.
//
// Used by the GetScan API to support cursor-based delta polling:
// the curate UI polls every 1s during a running scan, and without a
// cursor each poll re-fetches every row (including base64 favicon
// data URLs) — 100s of KB per second for big scans. With the cursor,
// each poll transfers only the new rows. Empty `since` (first call)
// still returns the full set so initial page load behaves as before.
func (s *Store) ListResultsSince(scanID, since string) ([]*Result, error) {
	var rows *sql.Rows
	var err error
	if since == "" {
		rows, err = s.db.Query(`SELECT `+resultColumns+` FROM scan_results WHERE scan_id = ?`, scanID)
	} else {
		rows, err = s.db.Query(`SELECT `+resultColumns+` FROM scan_results WHERE scan_id = ? AND created_at >= ?`, scanID, since)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []*Result{}
	for rows.Next() {
		r, err := scanResult(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		ki, kj := sortKeyForIP(out[i].Host), sortKeyForIP(out[j].Host)
		if ki != kj {
			return ki < kj
		}
		return out[i].Port < out[j].Port
	})
	return out, nil
}

// DetectionSummaryEntry is one row in the diagnostics detection summary.
type DetectionSummaryEntry struct {
	DetectorID    string `json:"detectorId"`
	Count         int    `json:"count"`
	DistinctHosts int    `json:"distinctHosts"`
	LastSeen      string `json:"lastSeen"`
}

// DetectionSummary aggregates how many results each detector has
// produced across all scans, plus a distinct-host count and the most
// recent observation. Surfaces in the diagnostics view so the admin
// can see at a glance which detectors are firing and which are dormant.
func (s *Store) DetectionSummary() ([]*DetectionSummaryEntry, error) {
	rows, err := s.db.Query(`
		SELECT detector_id,
		       COUNT(*) AS n,
		       COUNT(DISTINCT host) AS distinct_hosts,
		       MAX(created_at) AS last_seen
		FROM scan_results
		GROUP BY detector_id
		ORDER BY n DESC, detector_id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*DetectionSummaryEntry{}
	for rows.Next() {
		e := &DetectionSummaryEntry{}
		if err := rows.Scan(&e.DetectorID, &e.Count, &e.DistinctHosts, &e.LastSeen); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ListUnidentifiedResults returns every scan_result whose detector_id
// is the generic HTTP fallback (`core/http-80` / `core/http-443`) —
// i.e. an HTTP responder no specific detector recognized. Used by the
// diagnostics view to surface promotion candidates for new detectors.
// Deduplicated by (host, port) — keeps only the most-recent row per
// pair so the diagnostics view doesn't repeat the same service across
// every historical scan. Sorted newest-first.
func (s *Store) ListUnidentifiedResults() ([]*Result, error) {
	// Window-function approach keeps only the latest row per (host,port).
	// SQLite ≥ 3.25 supports ROW_NUMBER OVER; modernc.org/sqlite ships
	// new enough.
	rows, err := s.db.Query(`
		SELECT ` + resultColumns + `
		FROM (
			SELECT *, ROW_NUMBER() OVER (PARTITION BY host, port ORDER BY created_at DESC) AS rn
			FROM scan_results
			WHERE detector_id IN ('core/http-fallback', 'core/http-80', 'core/http-443')
		)
		WHERE rn = 1
		ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Result{}
	for rows.Next() {
		r, err := scanResult(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// sortKeyForIP turns a dotted-quad IPv4 string into the uint32 form so
// it can be compared numerically. Non-IPv4 input (shouldn't happen for
// our results, but be defensive) gets a large sentinel so it sorts to
// the end instead of crashing.
func sortKeyForIP(s string) uint32 {
	ip := net.ParseIP(s)
	if ip == nil {
		return ^uint32(0)
	}
	v4 := ip.To4()
	if v4 == nil {
		return ^uint32(0)
	}
	return uint32(v4[0])<<24 | uint32(v4[1])<<16 | uint32(v4[2])<<8 | uint32(v4[3])
}

// GetResult fetches a single result by ID, scoped to its scan to make
// the API's URL path safe (a result ID alone isn't enough).
func (s *Store) GetResult(scanID, resultID string) (*Result, error) {
	return getResult(s.db, scanID, resultID)
}

func getResult(q execer, scanID, resultID string) (*Result, error) {
	return scanResult(q.QueryRow(`SELECT `+resultColumns+` FROM scan_results WHERE id = ? AND scan_id = ?`, resultID, scanID))
}

// UpdateResultCategory changes the category slug on one result. Rejected
// on promoted rows (their tile is already on a dashboard; re-categorising
// would be misleading).
func (s *Store) UpdateResultCategory(scanID, resultID, category string) error {
	s.catMu.RLock()
	defer s.catMu.RUnlock()
	if err := s.checkCategory(category); err != nil {
		return err
	}
	res, err := s.db.Exec(
		`UPDATE scan_results SET category = ? WHERE id = ? AND scan_id = ? AND curate_state != ?`,
		category, resultID, scanID, CuratePromoted,
	)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrResultGone // replaced, gone or already added: never a quiet success
	}
	return nil
}

// ErrResultGone: the result is no longer in the scan (the scan replaced it,
// or it was deleted) or is already added, so nothing was written.
var ErrResultGone = errors.New("the result is no longer in the scan or is already added")

// UpdateResultCurate sets the curate state and overrides on one result.
// Called from PATCH /scans/{id}/results/{rid}. A row that is gone, or
// already added (promoted rows are read-only), is not written:
// ErrResultGone, never a quiet success.
func (s *Store) UpdateResultCurate(scanID, resultID, curateState string, overrides map[string]interface{}) error {
	overridesJSON := []byte("{}")
	if overrides != nil {
		if b, err := json.Marshal(overrides); err == nil {
			overridesJSON = b
		}
	}
	res, err := s.db.Exec(
		`UPDATE scan_results
		    SET curate_state = ?, curate_overrides = ?
		  WHERE id = ? AND scan_id = ? AND curate_state != ?`,
		curateState, string(overridesJSON), resultID, scanID, CuratePromoted,
	)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrResultGone
	}
	return nil
}

// MarkResultsPromoted flips each given result's curate_state to
// "promoted" in a single statement inside the caller's transaction.
// Caller must validate that none of the IDs are already promoted before
// calling — this method is the side-effect, not the guard.
func (s *Store) MarkResultsPromoted(tx *sql.Tx, scanID string, resultIDs []string) error {
	unique := map[string]bool{}
	for _, id := range resultIDs {
		unique[id] = true
	}
	if len(unique) == 0 {
		return nil
	}
	placeholders := make([]string, 0, len(unique))
	args := []interface{}{CuratePromoted, scanID, CuratePromoted}
	for id := range unique {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	// #nosec G202 -- only ? placeholder lists or a fixed/quote-escaped table name, never user input
	query := `UPDATE scan_results SET curate_state = ?
	          WHERE scan_id = ? AND curate_state != ? AND id IN (` +
		strings.Join(placeholders, ",") + `)`
	res, err := tx.Exec(query, args...)
	if err != nil {
		return err
	}
	// Every row must be marked: one the scan replaced, or one added by
	// another Add, since it was read means this Add is refused (the
	// caller's write is rolled back with it).
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if int(n) != len(unique) {
		return ErrResultGone
	}
	return nil
}

// RestartedScanReason is what a scan left unfinished by a restart says, on
// the scan list and the scan's own page.
const RestartedScanReason = "HOPS restarted before this scan finished. Start it again."

// MarkOrphanedScans is called once at orchestrator startup. A scan that was
// running, or still waiting to start (pending), when the previous process
// stopped has no worker any more: left as it is, it would show as running or
// pending for ever. Each becomes failed with RestartedScanReason, so the scan
// list shows what happened. Failing is safer than starting it again: a scan
// probes the network, and nobody asked for one at boot. It returns how many
// scans it marked.
func (s *Store) MarkOrphanedScans() (int, error) {
	res, err := s.db.Exec(
		`UPDATE scans
		   SET state = ?, finished_at = ?, error_message = ?
		 WHERE state IN (?, ?)`,
		StateFailed,
		hopstime.Stamp(time.Now()),
		RestartedScanReason,
		StateRunning, StatePending,
	)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// ErrIconCheck wraps a failure to check an icon (the check itself failed): a server
// error, never a refusal of the icon (Task 82 fix round 1, no silent failures).
var ErrIconCheck = errors.New("couldn't check the icon")
