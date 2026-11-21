package discovery

import (
	"database/sql"
	"fmt"
)

// Rows a scan replaced. Before Task 110 a scan with a home domain, near its
// end, found a service again by its name on the domain, and the row found by
// address gave way to it. The replacement was recorded in the database
// (scan_replaced_results, deleted with the scan). Scans no longer guess names
// under a home domain, so nothing replaces rows any more; the record is only
// read, so an old scan's results page and a refusal still say what happened.

// Replacement is a direct result an old scan's name-on-domain hit replaced: the removed
// row's name and address (as the admin last saw them), and the row that took
// its place.
type Replacement struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	ByID   string `json:"byId"`
	ByName string `json:"byName"`
	ByURL  string `json:"byUrl"`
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
