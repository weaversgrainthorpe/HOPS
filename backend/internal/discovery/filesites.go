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
	"net/netip"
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
	// FileCheckNotChecked: kept, but the check stopped before it was checked.
	FileCheckNotChecked = "not-checked"
)

// maxFileSites is the most addresses HOPS remembers in all (a fixed limit,
// not a setting): it bounds the stored list, every check and the list page.
const maxFileSites = 10000

// MaxFileSites is maxFileSites for the API's words.
const MaxFileSites = maxFileSites

// NotCheckedText is a not-checked address's last_error.
const NotCheckedText = "not checked (the check was stopped)"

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
	// LookupFailed counts NAMES, as the remembered list keeps a failed name
	// once whatever its ports and paths; the others count addresses.
	Public       int `json:"public"`
	LookupFailed int `json:"lookupFailed"`
	NoAddress    int `json:"noAddress"`
	NotLookedUp  int `json:"notLookedUp"`
	// The kept addresses' answers. They add up:
	// Kept == Answered + Errors + Outside + NoAnswer + NotChecked.
	Answered int `json:"answered"`
	Errors   int `json:"errors"`
	Outside  int `json:"outside"`
	NoAnswer int `json:"noAnswer"`
	// NotChecked: kept addresses the check didn't finish (it was stopped).
	NotChecked int `json:"notChecked"`
	// What came from the file that started this check (an upload; all zero on
	// Check again). KeptFromFile is how many of Kept were in the file, so
	// Kept - KeptFromFile were remembered from earlier files. The File* counts
	// are this file's own addresses by why they were skipped; every remembered
	// address of the file is kept or in one of them. FileSameName: this file's
	// addresses whose name couldn't be looked up but that share it with another
	// (the list keeps a name once, so LookupFailed counts it once).
	// FileKnown: the File* counts below were recorded (a summary saved before they existed lacks it,
	// so a missing breakdown is never read as zeros).
	FileKnown        bool `json:"fileKnown"`
	KeptFromFile     int  `json:"keptFromFile,omitempty"`
	FilePublic       int  `json:"filePublic,omitempty"`
	FileLookupFailed int  `json:"fileLookupFailed,omitempty"`
	FileSameName     int  `json:"fileSameName,omitempty"`
	FileNoAddress    int  `json:"fileNoAddress,omitempty"`
	FileNotLookedUp  int  `json:"fileNotLookedUp,omitempty"`
	// PathsFound: sites found by trying the file's paths on a kept address,
	// remembered as addresses of their own (not in the counts above).
	PathsFound int `json:"pathsFound"`
	// PathsNotKept: paths found that couldn't be remembered (the 10,000 limit).
	PathsNotKept int `json:"pathsNotKept,omitempty"`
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

// FileUploadNotes is what the upload that started a check read from its
// file (Task 126): its counts, the IP addresses it left out because they
// aren't on the home network, and the new ones the 10,000 limit kept out.
type FileUploadNotes struct {
	FileUploadCounts
	Public   int `json:"public"`
	NotSaved int `json:"notSaved"`
	// AlreadyRemembered: addresses of the file that HOPS already remembered
	// (so not new, and not counted in NotSaved).
	AlreadyRemembered int `json:"alreadyRemembered,omitempty"`
}

// FileCheckNotes is what one file check said, kept with it (scan_file_check)
// so its results page says it: Upload is nil on Check again, Summary nil
// until the check has ended.
type FileCheckNotes struct {
	Upload  *FileUploadNotes  `json:"upload,omitempty"`
	Summary *FileCheckSummary `json:"summary,omitempty"`
}

// SaveFileCheckUpload keeps what the upload read with the check it started.
func (s *Store) SaveFileCheckUpload(scanID string, u FileUploadNotes) error {
	b, err := json.Marshal(u)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO scan_file_check (scan_id, upload) VALUES (?, ?)
		ON CONFLICT(scan_id) DO UPDATE SET upload = excluded.upload`, scanID, string(b))
	return err
}

// saveFileCheckNotesSummary keeps a check's counts with it (whether or not
// it is still the last check: its own results page says them).
func (s *Store) saveFileCheckNotesSummary(c FileCheckSummary) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO scan_file_check (scan_id, summary) VALUES (?, ?)
		ON CONFLICT(scan_id) DO UPDATE SET summary = excluded.summary`, c.ScanID, string(b))
	return err
}

// FileCheckNotes is what a check said; empty (no upload, no summary) when
// nothing was kept for it.
func (s *Store) FileCheckNotes(scanID string) (*FileCheckNotes, error) {
	var upload, summary string
	err := s.db.QueryRow(`SELECT upload, summary FROM scan_file_check WHERE scan_id = ?`, scanID).Scan(&upload, &summary)
	if errors.Is(err, sql.ErrNoRows) {
		return &FileCheckNotes{}, nil
	}
	if err != nil {
		return nil, err
	}
	n := &FileCheckNotes{}
	if upload != "" {
		n.Upload = &FileUploadNotes{}
		if err := json.Unmarshal([]byte(upload), n.Upload); err != nil {
			return nil, fmt.Errorf("read what the upload found: %w", err)
		}
	}
	if summary != "" {
		n.Summary = &FileCheckSummary{}
		if err := json.Unmarshal([]byte(summary), n.Summary); err != nil {
			return nil, fmt.Errorf("read the check's counts: %w", err)
		}
	}
	return n, nil
}

// FileUpload is the last upload and the last check. LastCheck is the
// summary of the check named by CheckScanID, and nil until that check has
// finished: a check that is running, or one that never finished, never shows
// an older check's summary.
type FileUpload struct {
	At string `json:"uploadedAt"`
	FileUploadCounts
	CheckScanID    string            `json:"-"`
	CheckStartedAt string            `json:"-"`
	CheckedAt      string            `json:"checkedAt,omitempty"`
	LastCheck      *FileCheckSummary `json:"lastCheck"`
}

// publicLiteral reports whether a is an IP address written out that is not a
// home one (public, or a range HOPS never opens). That needs no lookup, so it
// is judged before anything is stored. A name can't be judged without one: it
// stays pending until the check looks it up.
func publicLiteral(a FileAddress) bool {
	ip, err := netip.ParseAddr(a.Host)
	return err == nil && !homeAddrIP(ip)
}

// DropPublicAddresses leaves out every IP address written out that is not on
// the home network, before anything is stored (privacy: HOPS keeps no list of
// public sites). It gives the rest, in order, and how many it left out.
func DropPublicAddresses(addrs []FileAddress) (home []FileAddress, public int) {
	home = make([]FileAddress, 0, len(addrs))
	for _, a := range addrs {
		if publicLiteral(a) {
			public++
			continue
		}
		home = append(home, a)
	}
	return home, public
}

// SaveFileAddresses remembers addresses (pending), adding only new ones, at
// most maxFileSites in all. It says how many were new, and how many new ones
// were not added because the limit was reached. Public IP addresses are never
// stored: the caller drops and counts them first (DropPublicAddresses), and
// they are skipped here too.
func (s *Store) SaveFileAddresses(addrs []FileAddress) (newCount, notSaved int, err error) {
	addrs, _ = DropPublicAddresses(addrs)
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback() // #nosec G104 -- a no-op after Commit
	var total int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM file_sites`).Scan(&total); err != nil {
		return 0, 0, err
	}
	ins, err := tx.Prepare(`INSERT OR IGNORE INTO file_sites (scheme, host, port, path, state, added_at) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, 0, err
	}
	defer ins.Close()
	has, err := tx.Prepare(`SELECT COUNT(*) FROM file_sites WHERE scheme = ? AND host = ? AND port = ? AND path = ?`)
	if err != nil {
		return 0, 0, err
	}
	defer has.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	for _, a := range addrs {
		if total >= maxFileSites {
			var n int
			if err := has.QueryRow(a.Scheme, a.Host, a.Port, a.Path).Scan(&n); err != nil {
				return 0, 0, err
			}
			if n == 0 {
				notSaved++
			}
			continue
		}
		res, err := ins.Exec(a.Scheme, a.Host, a.Port, a.Path, FileStatePending, now)
		if err != nil {
			return 0, 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, 0, err
		}
		newCount += int(n)
		total += int(n)
	}
	return newCount, notSaved, tx.Commit()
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
	var started sql.NullString
	err := s.db.QueryRow(`SELECT at, found, new_count, nmap_other, not_read, nmap_skipped, nmap_unreadable,
		check_scan_id, check_started_at, checked_at, check_summary
		FROM file_site_upload WHERE id = 1`).
		Scan(&at, &u.Found, &u.NewCount, &u.NmapOther, &u.NotRead, &u.NmapSkipped, &u.NmapUnread,
			&u.CheckScanID, &started, &checkedAt, &summary)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.At, u.CheckedAt, u.CheckStartedAt = at.String, checkedAt.String, started.String
	if summary != "" {
		var c FileCheckSummary
		if err := json.Unmarshal([]byte(summary), &c); err != nil {
			return nil, fmt.Errorf("read the last check's summary: %w", err)
		}
		if c.ScanID == u.CheckScanID {
			u.LastCheck = &c
		}
	}
	return &u, nil
}

// BeginFileCheck clears the last check before a new one runs (the
// stale-data rule): the summary is emptied and marked "checking since now"
// for scanID, and every address goes back to pending with no answer. If the
// check then never finishes, nothing from the older check is shown as its
// result.
func (s *Store) BeginFileCheck(scanID string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // #nosec G104 -- a no-op after Commit
	if _, err := tx.Exec(`
		INSERT INTO file_site_upload (id, check_scan_id, check_started_at, checked_at, check_summary) VALUES (1, ?, ?, NULL, '')
		ON CONFLICT(id) DO UPDATE SET check_scan_id = excluded.check_scan_id,
			check_started_at = excluded.check_started_at, checked_at = NULL, check_summary = ''`,
		scanID, now); err != nil {
		return err
	}
	// A kept address stays kept (it is judged again, and a backup taken
	// meanwhile still holds it); every other one is unchecked again.
	if _, err := tx.Exec(`UPDATE file_sites SET state = CASE WHEN state = ? THEN state ELSE ? END,
		last_state = '', last_status = 0, last_url = '', last_error = '', last_checked_at = NULL`,
		FileStateKept, FileStatePending); err != nil {
		return err
	}
	return tx.Commit()
}

// saveFileCheckSummary records a check's counts, only while that check is
// still the current one (a Forget or a newer check is never overwritten).
func (s *Store) saveFileCheckSummary(c FileCheckSummary) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = s.db.Exec(`UPDATE file_site_upload SET checked_at = ?, check_summary = ? WHERE id = 1 AND check_scan_id = ?`,
		now, string(b), c.ScanID)
	return err
}

// FileSites is every remembered address, oldest first (at most
// maxFileSites, the most there can be).
func (s *Store) FileSites() ([]FileSite, error) {
	return s.fileSitesWhere(`1 = 1`, 0, maxFileSites)
}

// FileSitesPage is one page of the addresses whose state is one of states,
// oldest first.
func (s *Store) FileSitesPage(states []string, offset, limit int) ([]FileSite, error) {
	if len(states) == 0 {
		return []FileSite{}, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(states)), ",")
	args := make([]any, len(states))
	for i, st := range states {
		args[i] = st
	}
	return s.fileSitesWhere(`state IN (`+ph+`)`, offset, limit, args...)
}

// FileSitesSearch is one page of the addresses whose state is one of states
// and whose address holds q (capitals ignored), oldest first, with how many
// match in all. An empty q matches every one.
func (s *Store) FileSitesSearch(states []string, q string, offset, limit int) ([]FileSite, int, error) {
	if len(states) == 0 {
		return []FileSite{}, 0, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(states)), ",")
	args := make([]any, 0, len(states)+2)
	for _, st := range states {
		args = append(args, st)
	}
	where := `state IN (` + ph + `)`
	if q = strings.TrimSpace(q); q != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(q) + "%"
		// The address exactly as the list shows it (FileAddressText: no "scheme://" when none was
		// written, no ":port" when it is 0, an IPv6 host in brackets), with a "/" after it so a search
		// typed with the usual trailing slash ("http://nas.lan/") still finds "http://nas.lan"; or
		// just its host and path.
		where += ` AND (((CASE WHEN scheme = '' THEN '' ELSE scheme || '://' END)
			|| (CASE WHEN instr(host, ':') > 0 THEN '[' || host || ']' ELSE host END)
			|| (CASE WHEN port = 0 THEN '' ELSE ':' || port END)
			|| path || '/') LIKE ? ESCAPE '\' OR (host || path) LIKE ? ESCAPE '\')`
		args = append(args, like, like)
	}
	var total int
	// #nosec G202 -- where is fixed text and ? placeholders, never user input
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM file_sites WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.fileSitesWhere(where, offset, limit, args...)
	return rows, total, err
}

// FileSiteCounts is how many remembered addresses are in each state.
func (s *Store) FileSiteCounts() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT state, COUNT(*) FROM file_sites GROUP BY state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}

func (s *Store) fileSitesWhere(where string, offset, limit int, args ...any) ([]FileSite, error) {
	args = append(args, limit, offset)
	// #nosec G202 -- where is a fixed condition or a ? placeholder list, never user input
	rows, err := s.db.Query(`
		SELECT scheme, host, port, path, state, added_at, last_state, last_status, last_url, last_error, last_checked_at
		FROM file_sites WHERE `+where+` ORDER BY rowid LIMIT ? OFFSET ?`, args...)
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

// ForgetFileSites clears the remembered addresses and the upload summary,
// with the deleted bytes overwritten (secureDelete, then checkpointWAL).
func (s *Store) ForgetFileSites() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // #nosec G104 -- a no-op after Commit
	if err := secureDelete(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM file_sites`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM file_site_upload`); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.checkpointWAL()
}

// secureDelete turns on SQLite's secure_delete for the connection tx runs
// on, so a deleted address's bytes are overwritten with zeros, never left
// readable in the database file's free pages.
func secureDelete(tx *sql.Tx) error {
	if _, err := tx.Exec(`PRAGMA secure_delete=ON`); err != nil {
		return fmt.Errorf("couldn't turn on secure delete: %w", err)
	}
	return nil
}

// checkpointWAL copies the write-ahead log into the database file and empties
// it, so deleted addresses don't stay readable in the log's older pages.
// "Busy" (another connection still reading) is an error: the deleted
// addresses may then stay in the log until a later checkpoint.
func (s *Store) checkpointWAL() error {
	var busy, logPages, done int
	if err := s.db.QueryRow(checkpointSQL).Scan(&busy, &logPages, &done); err != nil {
		return fmt.Errorf("%w: %w", errJournalNotTidied, err)
	}
	if busy != 0 {
		return fmt.Errorf("%w: the database was busy", errJournalNotTidied)
	}
	return nil
}

// checkpointSQL is the checkpoint checkpointWAL runs. A var so tests can make
// it fail.
var checkpointSQL = `PRAGMA wal_checkpoint(TRUNCATE)`

// errJournalNotTidied: the deletes were saved, but the write-ahead log still
// holds the deleted addresses' old pages until a later checkpoint.
var errJournalNotTidied = errors.New("couldn't tidy the database's journal file")

// JournalNotTidied reports whether err is only that: the deletes were saved.
func JournalNotTidied(err error) bool { return errors.Is(err, errJournalNotTidied) }

// DeletePublicFileSites (it always ends with checkpointWAL) deletes, once at start-up, any public address an
// older HOPS left in file_sites: an IP address written out that is not on the
// home network (older versions stored them until a check ran), or a row
// marked public. The deleted bytes are overwritten (secureDelete) and the
// journal emptied (checkpointWAL), so no hidden copy stays on disk or in a
// later backup. It says how many it deleted.
func (s *Store) DeletePublicFileSites() (int, error) {
	rows, err := s.db.Query(`SELECT scheme, host, port, path, state FROM file_sites`)
	if err != nil {
		return 0, err
	}
	var gone []FileAddress
	for rows.Next() {
		var a FileAddress
		var state string
		if err := rows.Scan(&a.Scheme, &a.Host, &a.Port, &a.Path, &state); err != nil {
			rows.Close() // #nosec G104 -- the scan error is returned
			return 0, err
		}
		if state == FileStatePublic || publicLiteral(a) {
			gone = append(gone, a)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close() // #nosec G104 -- the read error is returned
		return 0, err
	}
	rows.Close() // #nosec G104 -- read-only, fully read
	if len(gone) == 0 {
		// Nothing to delete, but a check cut short by a crash may have left
		// deleted addresses in the write-ahead log: a start-up always clears
		// it, so "Restart HOPS to clear it" holds.
		return 0, s.checkpointWAL()
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() // #nosec G104 -- a no-op after Commit
	if err := secureDelete(tx); err != nil {
		return 0, err
	}
	for _, a := range gone {
		if _, err := tx.Exec(`DELETE FROM file_sites WHERE scheme = ? AND host = ? AND port = ? AND path = ?`,
			a.Scheme, a.Host, a.Port, a.Path); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(gone), s.checkpointWAL()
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

// markFileNotChecked records kept addresses the check didn't finish.
func (s *Store) markFileNotChecked(addrs []FileAddress) error {
	if len(addrs) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // #nosec G104 -- a no-op after Commit
	stmt, err := tx.Prepare(`UPDATE file_sites SET last_state = ?, last_status = 0, last_url = '', last_error = ?, last_checked_at = ?
		WHERE scheme = ? AND host = ? AND port = ? AND path = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	for _, a := range addrs {
		if _, err := stmt.Exec(FileCheckNotChecked, NotCheckedText, now, a.Scheme, a.Host, a.Port, a.Path); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// setFileStates writes each address's classification in one transaction.
// Public addresses are deleted (secure_delete, then a journal checkpoint).
// An address whose name couldn't be looked up keeps only its name and that
// state: its port and path are dropped, and nothing about it is guessed.
func (s *Store) setFileStates(states map[FileAddress]string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // #nosec G104 -- a no-op after Commit
	if err := secureDelete(tx); err != nil {
		return err
	}
	nameOnly, err := tx.Prepare(`INSERT OR IGNORE INTO file_sites (scheme, host, port, path, state, added_at) VALUES ('', ?, 0, '', ?, ?)`)
	if err != nil {
		return err
	}
	defer nameOnly.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	deleted := false
	stmt, err := tx.Prepare(`UPDATE file_sites SET state = ? WHERE scheme = ? AND host = ? AND port = ? AND path = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	del, err := tx.Prepare(`DELETE FROM file_sites WHERE scheme = ? AND host = ? AND port = ? AND path = ?`)
	if err != nil {
		return err
	}
	defer del.Close()
	for a, st := range states {
		if st == FileStatePublic {
			// Privacy: HOPS keeps no list of public sites (someone's bookmarks of
			// google.com and the like). Only the count stays, in the check summary.
			if _, err := del.Exec(a.Scheme, a.Host, a.Port, a.Path); err != nil {
				return err
			}
			deleted = true
			continue
		}
		if st == FileStateLookupFail && (a.Scheme != "" || a.Port != 0 || a.Path != "") {
			// Only the name stays, with "couldn't look it up".
			if _, err := del.Exec(a.Scheme, a.Host, a.Port, a.Path); err != nil {
				return err
			}
			if _, err := nameOnly.Exec(a.Host, FileStateLookupFail, now); err != nil {
				return err
			}
			deleted = true
			continue
		}
		if _, err := stmt.Exec(st, a.Scheme, a.Host, a.Port, a.Path); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if deleted {
		return s.checkpointWAL()
	}
	return nil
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

// addFoundPath remembers a site found by trying a file's path on the kept
// address main (its main page), as a kept address of its own. It is added
// only while main is still remembered (a Forget during the check wins) and
// the list is under maxFileSites. It reports whether a is now remembered.
func (s *Store) addFoundPath(main, a FileAddress) (bool, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := s.db.Exec(`
		INSERT OR IGNORE INTO file_sites (scheme, host, port, path, state, added_at)
		SELECT ?, ?, ?, ?, ?, ?
		WHERE EXISTS (SELECT 1 FROM file_sites WHERE scheme = ? AND host = ? AND port = ? AND path = ?)
		  AND (SELECT COUNT(*) FROM file_sites) < ?`,
		a.Scheme, a.Host, a.Port, a.Path, FileStateKept, now,
		main.Scheme, main.Host, main.Port, main.Path, maxFileSites); err != nil {
		return false, err
	}
	res, err := s.db.Exec(`UPDATE file_sites SET state = ? WHERE scheme = ? AND host = ? AND port = ? AND path = ?`,
		FileStateKept, a.Scheme, a.Host, a.Port, a.Path)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
