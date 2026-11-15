package discovery

import (
	"database/sql"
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
	_, err := s.db.Exec(`INSERT OR REPLACE INTO scan_replaced_results
		(old_id, scan_id, name, url, by_id, by_name, by_url) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		oldID, scanID, r.Name, r.URL, r.ByID, r.ByName, r.ByURL)
	return err
}

// ReplacedResults is the scan's replaced results, by old id.
func (s *Store) ReplacedResults(scanID string) (map[string]Replacement, error) {
	rows, err := s.db.Query(`SELECT old_id, name, url, by_id, by_name, by_url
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
