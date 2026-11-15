package discovery

import (
	"database/sql"
	"errors"
	"fmt"
)

// Rows a scan replaces: near its end, a scan with an internal domain finds a
// service again by its name on the domain (forward enumeration) and the row
// found by address gives way to it (emitForwardEnumDeduped). What the admin
// did to the old row moves to the new one (carryCurate), and the replacement
// is recorded in the database (scan_replaced_results, deleted with the scan),
// so the results page and a refusal can say what happened, even after a
// restart.

// Replacement is a direct result a forward-enum hit replaced: the removed
// row's name and address (as the admin last saw them), and the row that took
// its place.
type Replacement struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	ByID   string `json:"byId"`
	ByName string `json:"byName"`
	ByURL  string `json:"byUrl"`
}

// displayName / displayURL: the row as the admin saw it (a typed name or
// address wins).
func displayName(r *Result) string {
	if v, ok := r.CurateOverrides["name"].(string); ok && v != "" {
		return v
	}
	return r.SuggestedName
}

func displayURL(r *Result) string {
	if v, ok := r.CurateOverrides["url"].(string); ok && v != "" {
		return v
	}
	return r.SuggestedURL
}

// carryCurate moves the replaced rows' state to fe (before fe is stored):
//   - added (promoted) wins: the service is already a tile, so the new row is
//     marked added too and can't be added a second time;
//   - else ticked (selected) moves;
//   - the first edited row's overrides move, except a name or address that is
//     only the old suggestion (the new row's own are better: its name on the
//     domain), and its icon unless it was chosen in Edit… (the new row
//     settles its own by the same rule).
func carryCurate(fe *Result, olds []*Result) {
	state := fe.CurateState
	for _, o := range olds {
		switch {
		case o.CurateState == CuratePromoted:
			state = CuratePromoted
		case o.CurateState == CurateSelected && state != CuratePromoted:
			state = CurateSelected
		}
	}
	if state != "" {
		fe.CurateState = state
	}
	for _, o := range olds {
		if len(o.CurateOverrides) == 0 {
			continue
		}
		ov := make(map[string]interface{}, len(o.CurateOverrides))
		for k, v := range o.CurateOverrides {
			ov[k] = v
		}
		if v, _ := ov["name"].(string); v == "" || v == o.SuggestedName {
			delete(ov, "name")
		}
		if v, _ := ov["url"].(string); v == "" || v == o.SuggestedURL {
			delete(ov, "url")
		}
		if ov["edited"] != true {
			delete(ov, "icon")
			delete(ov, "iconUrl")
		}
		if len(ov) == 0 {
			continue
		}
		if fe.CurateOverrides == nil {
			fe.CurateOverrides = map[string]interface{}{}
		}
		for k, v := range ov {
			fe.CurateOverrides[k] = v
		}
		break
	}
}

// RecordReplaced stores that result oldID of scan was replaced.
func (s *Store) RecordReplaced(scanID, oldID string, r Replacement) error {
	return recordReplaced(s.db, scanID, oldID, r)
}

func recordReplaced(q execer, scanID, oldID string, r Replacement) error {
	_, err := q.Exec(`INSERT OR REPLACE INTO scan_replaced_results
		(old_id, scan_id, name, url, by_id, by_name, by_url) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		oldID, scanID, r.Name, r.URL, r.ByID, r.ByName, r.ByURL)
	return err
}

// ReplacedResults is the scan's replaced results, by old id.
func (s *Store) ReplacedResults(scanID string) (map[string]Replacement, error) {
	return replacedResults(s.db, scanID)
}

// ReplacedResultsTx is ReplacedResults inside the caller's transaction.
func (s *Store) ReplacedResultsTx(tx *sql.Tx, scanID string) (map[string]Replacement, error) {
	return replacedResults(tx, scanID)
}

func replacedResults(q execer, scanID string) (map[string]Replacement, error) {
	rows, err := q.Query(`SELECT old_id, name, url, by_id, by_name, by_url
		FROM scan_replaced_results WHERE scan_id = ?`, scanID)
	if err != nil {
		return nil, fmt.Errorf("read replaced results: %w", err)
	}
	defer rows.Close()
	out := map[string]Replacement{}
	for rows.Next() {
		var id string
		var r Replacement
		if err := rows.Scan(&id, &r.Name, &r.URL, &r.ByID, &r.ByName, &r.ByURL); err != nil {
			return nil, fmt.Errorf("read replaced results: %w", err)
		}
		out[id] = r
	}
	if err := rows.Err(); err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("read replaced results: %w", err)
	}
	return out, nil
}

// ReplaceResults inserts fe in place of the rows oldIDs, in ONE transaction:
// the old rows are read (as they are now), their tick, edits and added state
// carried onto fe (carryCurate), fe inserted, the old rows deleted and each
// replacement recorded. SQLite runs one writer at a time, so an Add or a row
// edit lands wholly before (its state is carried) or wholly after (it finds
// the row gone: ErrResultGone) — never in between. Old ids no longer there
// are skipped. Returns the rows replaced.
func (s *Store) ReplaceResults(scanID string, fe *Result, oldIDs []string) ([]*Result, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck // committed below on success
	var olds []*Result
	for _, id := range oldIDs {
		old, gerr := getResult(tx, scanID, id)
		if errors.Is(gerr, sql.ErrNoRows) {
			continue
		}
		if gerr != nil {
			return nil, gerr
		}
		olds = append(olds, old)
	}
	carryCurate(fe, olds)
	if err := insertResult(tx, fe); err != nil {
		return nil, err
	}
	for _, old := range olds {
		if _, err := tx.Exec(`DELETE FROM scan_results WHERE id = ? AND scan_id = ?`, old.ID, scanID); err != nil {
			return nil, err
		}
		if err := recordReplaced(tx, scanID, old.ID, Replacement{Name: displayName(old), URL: displayURL(old), ByID: fe.ID, ByName: fe.SuggestedName, ByURL: fe.SuggestedURL}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return olds, nil
}
