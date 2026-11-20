package discovery

// The remembered sites from a file (Part 3): the file_sites and
// file_site_upload tables. Only addresses (scheme, host, port, path) and
// counts are stored, never the file's text.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// A remembered address's state (file_sites.state).
const (
	FileStatePending     = "pending"       // saved by an upload, not classified yet
	FileStateKept        = "kept"          // on the home network: checked
	FileStatePublic      = "public"        // not on the home network or home domain
	FileStateLookupFail  = "lookup-failed" // its name couldn't be looked up
	FileStateNoAddress   = "no-address"    // its name looked up to no address at all
	FileStateNotLookedUp = "not-looked-up" // its name was never looked up (cap, or the check stopped)
)

// A kept address's last check (file_sites.last_state).
const (
	FileCheckAnswered = "answered"  // answered (2xx or 3xx)
	FileCheckError    = "error"     // answered with an error code (4xx, 5xx)
	FileCheckNoAnswer = "no-answer" // didn't answer
	FileCheckOutside  = "outside"   // sends visitors outside the home network
)

// fileRowSource is raw_fingerprint "source" on a file check's rows.
const fileRowSource = "file"

// OutsideHomeText is what a row says when its address redirects outside the
// home network (the redirect is not followed).
const OutsideHomeText = "Sends visitors outside your home network"

// FileSite is one remembered address.
type FileSite struct {
	Scheme string `json:"-"`
	Host   string `json:"-"`
	Port   int    `json:"-"`
	Path   string `json:"-"`
	// URL is the address as it was kept (no scheme when none was written).
	URL           string `json:"url"`
	State         string `json:"state"`
	AddedAt       string `json:"addedAt"`
	LastState     string `json:"lastState,omitempty"`
	LastStatus    int    `json:"lastStatus,omitempty"`
	LastURL       string `json:"lastUrl,omitempty"`
	LastError     string `json:"lastError,omitempty"`
	LastCheckedAt string `json:"lastCheckedAt,omitempty"`
}

func (f FileSite) address() FileAddress {
	return FileAddress{Scheme: f.Scheme, Host: f.Host, Port: f.Port, Path: f.Path}
}

// FileAddressText is how an address is shown: scheme://host[:port]path, or
// host[:port] when no scheme was written.
func FileAddressText(a FileAddress) string {
	host := a.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if a.Port != 0 {
		host += ":" + strconv.Itoa(a.Port)
	}
	if a.Scheme == "" {
		return host + a.Path
	}
	return a.Scheme + "://" + host + a.Path
}

// fileURLWith is a as an http(s) address with scheme (a's own when written).
func fileURLWith(a FileAddress, scheme string) string {
	host := a.Host
	if a.Port != 0 {
		host = net.JoinHostPort(a.Host, strconv.Itoa(a.Port))
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	path := a.Path
	if path == "" {
		path = "/"
	}
	return scheme + "://" + host + path
}

// FileCheckSummary is the last file check's counts.
type FileCheckSummary struct {
	ScanID string `json:"scanId"`
	// Kept: on the home network, and checked.
	Kept int `json:"kept"`
	// Ignored by why: not on the home network, couldn't look up the name,
	// name never looked up (more than 10,000 names, or the check stopped).
	Public       int `json:"public"`
	LookupFailed int `json:"lookupFailed"`
	NoAddress    int `json:"noAddress"`
	NotLookedUp  int `json:"notLookedUp"`
	// The kept ones' answers.
	Answered int `json:"answered"`
	Errors   int `json:"errors"`
	Outside  int `json:"outside"`
	NoAnswer int `json:"noAnswer"`
	// PathsFound: sites found by trying the file's paths on a kept name.
	PathsFound int `json:"pathsFound"`
	// NotChecked: kept addresses the check never reached (it stopped).
	NotChecked int `json:"notChecked"`
	// Stopped says why the check ended early ("" when it finished).
	Stopped string `json:"stopped,omitempty"`
}

// FileUploadCounts is what one upload read from its file.
type FileUploadCounts struct {
	Found       int  `json:"found"`
	NewCount    int  `json:"newCount"`
	NmapOther   int  `json:"nmapOther"`
	NotRead     int  `json:"notRead"`
	NmapSkipped int  `json:"nmapSkipped"`
	NmapUnread  bool `json:"nmapUnreadable"`
}

// FileUpload is the last upload and the last check.
type FileUpload struct {
	At string `json:"uploadedAt"`
	FileUploadCounts
	CheckedAt string            `json:"checkedAt,omitempty"`
	LastCheck *FileCheckSummary `json:"lastCheck"`
}

// SaveFileAddresses remembers addresses (pending), adding only new ones, and
// says how many were new.
func (s *Store) SaveFileAddresses(addrs []FileAddress) (newCount int, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() // #nosec G104 -- a no-op after Commit
	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO file_sites (scheme, host, port, path, state, added_at) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	for _, a := range addrs {
		res, err := stmt.Exec(a.Scheme, a.Host, a.Port, a.Path, FileStatePending, now)
		if err != nil {
			return 0, err
		}
		if n, err := res.RowsAffected(); err != nil {
			return 0, err
		} else {
			newCount += int(n)
		}
	}
	return newCount, tx.Commit()
}

// SaveFileUpload records an upload's counts.
func (s *Store) SaveFileUpload(c FileUploadCounts) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.Exec(`
		INSERT INTO file_site_upload (id, at, found, new_count, nmap_other, not_read, nmap_skipped, nmap_unreadable)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET at = excluded.at, found = excluded.found,
			new_count = excluded.new_count, nmap_other = excluded.nmap_other, not_read = excluded.not_read,
			nmap_skipped = excluded.nmap_skipped, nmap_unreadable = excluded.nmap_unreadable`,
		now, c.Found, c.NewCount, c.NmapOther, c.NotRead, c.NmapSkipped, c.NmapUnread)
	return err
}

// FileUploadSummary is the last upload and check, or nil when there has
// been none.
func (s *Store) FileUploadSummary() (*FileUpload, error) {
	var u FileUpload
	var at, checkedAt sql.NullString
	var summary string
	err := s.db.QueryRow(`SELECT at, found, new_count, nmap_other, not_read, nmap_skipped, nmap_unreadable, checked_at, check_summary
		FROM file_site_upload WHERE id = 1`).
		Scan(&at, &u.Found, &u.NewCount, &u.NmapOther, &u.NotRead, &u.NmapSkipped, &u.NmapUnread, &checkedAt, &summary)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.At, u.CheckedAt = at.String, checkedAt.String
	if summary != "" {
		var c FileCheckSummary
		if err := json.Unmarshal([]byte(summary), &c); err != nil {
			return nil, fmt.Errorf("read the last check's summary: %w", err)
		}
		u.LastCheck = &c
	}
	return &u, nil
}

// saveFileCheckSummary records a check's counts.
func (s *Store) saveFileCheckSummary(c FileCheckSummary) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = s.db.Exec(`
		INSERT INTO file_site_upload (id, check_scan_id, checked_at, check_summary) VALUES (1, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET check_scan_id = excluded.check_scan_id,
			checked_at = excluded.checked_at, check_summary = excluded.check_summary`,
		c.ScanID, now, string(b))
	return err
}

// FileSites is every remembered address, oldest first.
func (s *Store) FileSites() ([]FileSite, error) {
	rows, err := s.db.Query(`
		SELECT scheme, host, port, path, state, added_at, last_state, last_status, last_url, last_error, last_checked_at
		FROM file_sites ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FileSite{}
	for rows.Next() {
		var f FileSite
		var checked sql.NullString
		if err := rows.Scan(&f.Scheme, &f.Host, &f.Port, &f.Path, &f.State, &f.AddedAt,
			&f.LastState, &f.LastStatus, &f.LastURL, &f.LastError, &checked); err != nil {
			return nil, err
		}
		f.LastCheckedAt = checked.String
		f.URL = FileAddressText(f.address())
		out = append(out, f)
	}
	return out, rows.Err()
}

// ForgetFileSites clears the remembered addresses and the upload summary.
func (s *Store) ForgetFileSites() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // #nosec G104 -- a no-op after Commit
	if _, err := tx.Exec(`DELETE FROM file_sites`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM file_site_upload`); err != nil {
		return err
	}
	return tx.Commit()
}

// LastFileScanID is the newest file check's scan id, or "".
func (s *Store) LastFileScanID() (string, error) {
	var id string
	err := s.db.QueryRow(`SELECT id FROM scans WHERE cidr = ? ORDER BY created_at DESC, rowid DESC LIMIT 1`, FileScanCIDR).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// FileCheckRunning says whether a file check is pending or running.
func (s *Store) FileCheckRunning() (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM scans WHERE cidr = ? AND state IN (?, ?)`,
		FileScanCIDR, StatePending, StateRunning).Scan(&n)
	return n > 0, err
}

// setFileStates writes each address's classification in one transaction.
func (s *Store) setFileStates(states map[FileAddress]string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // #nosec G104 -- a no-op after Commit
	stmt, err := tx.Prepare(`UPDATE file_sites SET state = ? WHERE scheme = ? AND host = ? AND port = ? AND path = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for a, st := range states {
		if _, err := stmt.Exec(st, a.Scheme, a.Host, a.Port, a.Path); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// recordFileCheck stores one kept address's answer.
func (s *Store) recordFileCheck(a FileAddress, state string, status int, answeredURL, errText string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.Exec(`
		UPDATE file_sites SET last_state = ?, last_status = ?, last_url = ?, last_error = ?, last_checked_at = ?
		WHERE scheme = ? AND host = ? AND port = ? AND path = ?`,
		state, status, answeredURL, errText, now, a.Scheme, a.Host, a.Port, a.Path)
	return err
}

// addFoundPath remembers a site found by trying a file's path on a kept
// name, as a kept address of its own. It reports whether it was new.
func (s *Store) addFoundPath(a FileAddress) (bool, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.Exec(`INSERT OR IGNORE INTO file_sites (scheme, host, port, path, state, added_at) VALUES (?, ?, ?, ?, ?, ?)`,
		a.Scheme, a.Host, a.Port, a.Path, FileStateKept, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		_, err = s.db.Exec(`UPDATE file_sites SET state = ? WHERE scheme = ? AND host = ? AND port = ? AND path = ?`,
			FileStateKept, a.Scheme, a.Host, a.Port, a.Path)
	}
	return n > 0, err
}
