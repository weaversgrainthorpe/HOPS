package discovery

// Sites from a file (Task 142: only this file). A check covers the addresses
// in the file just given, and nothing else: HOPS keeps no list of addresses
// between checks, and never keeps the file. What one check found is kept with
// it, like any scan: its rows, its counts (scan_file_check) and every address
// that didn't become a row, in a group with why (scan_file_entries). Public
// sites are listed by host name only. Deleted with the check.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// fileRowSource is raw_fingerprint "source" on a file check's rows.
const fileRowSource = "file"

// OutsideHomeText is what a row says when its address redirects outside the
// home network (the redirect is not followed).
const OutsideHomeText = "Sends visitors outside your home network"

// One address's answer (fileAnswer.state).
const (
	FileCheckAnswered = "answered"  // answered (2xx or 3xx)
	FileCheckError    = "error"     // answered with an error code (4xx, 5xx)
	FileCheckNoAnswer = "no-answer" // didn't answer
	FileCheckOutside  = "outside"   // sends visitors outside the home network
)

// The groups an address of the file is in when it didn't become a row
// (scan_file_entries.grp). Every address of the file is in exactly one group
// or is a row's own link: FileCheckSummary adds them up.
const (
	FileGroupOtherPath  = "other-path"  // another path of a row's site, offered in its address box
	FileGroupBehind     = "behind"      // the address a name of the file forwards to (the name's row says it)
	FileGroupPublic     = "public"      // not on the home network: counted, listed by host name only
	FileGroupLookup     = "lookup"      // its name couldn't be looked up (or led nowhere, or wasn't looked up)
	FileGroupNoAnswer   = "no-answer"   // didn't answer
	FileGroupNotPage    = "not-page"    // answered, but not with a page a person can open
	FileGroupNotChecked = "not-checked" // the check stopped before it was checked
	FileGroupNotRead    = "not-read"    // past a limit on what HOPS reads from one file (host name only)
)

// FileGroups is every group, in the order the results page shows them.
var FileGroups = []string{FileGroupOtherPath, FileGroupBehind, FileGroupPublic, FileGroupLookup,
	FileGroupNoAnswer, FileGroupNotPage, FileGroupNotChecked, FileGroupNotRead}

// privateFileGroups hold names or addresses that may be public sites
// (someone's bookmarks, or a public address a proxy forwards to, never
// checked): a backup copy never holds them (database/scrub.go uses the same list).
var privateFileGroups = []string{FileGroupBehind, FileGroupPublic, FileGroupLookup, FileGroupNotRead}

// PrivateFileGroups is privateFileGroups for the backup scrub.
func PrivateFileGroups() []string { return append([]string(nil), privateFileGroups...) }

// Why an address's name wasn't judged (FileGroupLookup's reasons).
const (
	LookupFailedText = "HOPS couldn't look up its name"
	NoAddressText    = "Its name doesn't lead to any address"
	NotLookedUpText  = "Its name wasn't looked up (HOPS looks up at most 10,000 names in one check, or the check stopped)"
	NotCheckedText   = "Not checked: the check stopped first"
	// OtherPathText leads an other path's reason, then the row's link: once
	// one path of a site answered, its other paths weren't checked.
	OtherPathText = "Not checked: offered in the address box of "
)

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

// FileCheckSummary is one check's counts. Every address of the file is
// counted once: Found == Accounted() (Rows are the file's addresses that are
// a row's own link; whether a row is already on a dashboard is said by the
// results page, which reads the dashboards).
type FileCheckSummary struct {
	ScanID       string `json:"scanId"`
	Found        int    `json:"found"`
	Rows         int    `json:"rows"`
	OtherPaths   int    `json:"otherPaths"`
	BehindProxy  int    `json:"behindProxy"`
	Public       int    `json:"public"`
	LookupFailed int    `json:"lookupFailed"`
	NoAnswer     int    `json:"noAnswer"`
	NotPage      int    `json:"notPage"`
	NotChecked   int    `json:"notChecked"`
	NotRead      int    `json:"notRead"`
	// PathsFound: sites found by trying the file's path words (like /grafana)
	// on an address whose main page is no use. Not addresses of the file, so
	// not in Found.
	PathsFound int `json:"pathsFound"`
	// Stopped says why the check ended early ("" when it finished).
	Stopped string `json:"stopped,omitempty"`
	// EntriesUnsaved (Task 161): the groups' addresses couldn't be saved
	// when the check ran, so only their counts are left (never read as a
	// copy restored from a backup).
	EntriesUnsaved bool `json:"entriesUnsaved,omitempty"`
}

// Accounted is the sum of the groups: equal to Found when nothing is lost.
func (s FileCheckSummary) Accounted() int {
	return s.Rows + s.OtherPaths + s.BehindProxy + s.Public + s.LookupFailed + s.NoAnswer + s.NotPage + s.NotChecked + s.NotRead
}

// FileUploadNotes is what the upload that started a check read from its file.
type FileUploadNotes struct {
	// Found: the addresses in the file (the ones read and the ones not read).
	Found       int  `json:"found"`
	NotRead     int  `json:"notRead"`
	NmapOther   int  `json:"nmapOther"`
	NmapSkipped int  `json:"nmapSkipped"`
	NmapUnread  bool `json:"nmapUnreadable"`
	// CaddyUnread: the file is shaped like Caddy's JSON config but isn't
	// valid JSON; JSONUnread: shaped like JSON (not Caddy's), not valid JSON.
	CaddyUnread bool `json:"caddyUnreadable"`
	JSONUnread  bool `json:"jsonUnreadable"`
	// ProxyLocal: forwarded-to addresses that are container names or
	// localhost, which HOPS can't check from here.
	ProxyLocal int `json:"proxyLocal"`
	// ProxyNotPaired: names and forwarded-to addresses past the most HOPS matches.
	ProxyNotPaired int `json:"proxyNotPaired"`
	// ProxyNoAddress: names in proxy settings forwarded only to addresses HOPS can't use (Task 164).
	ProxyNoAddress int `json:"proxyNoAddress"`
	// ProxyTooDeep: Caddy JSON routes and Traefik settings nested deeper than HOPS reads.
	ProxyTooDeep int `json:"proxyTooDeep"`
	// NPMUnread: shaped like an Nginx Proxy Manager export, not valid JSON (Task 161).
	NPMUnread bool `json:"npmUnreadable,omitempty"`
	// CaddyNoSites: Caddy's JSON config with no site HOPS can read (Task 161).
	CaddyNoSites bool `json:"caddyNoSites,omitempty"`
	// ProxySites: site names the proxy settings forward somewhere (Task 161):
	// above 0, the file is a reverse proxy's settings.
	ProxySites int `json:"proxySites,omitempty"`
	// ProxyPatterns: site names that are patterns, not one site's name (fix round).
	ProxyPatterns int `json:"proxyPatterns,omitempty"`
}

// Said when a file shaped like JSON couldn't be read as JSON: in the upload's
// answer when no check starts, and on the check's results page (the page
// keeps the same words, tenet 12).
const (
	FileCaddyUnreadableText = "This file looks like Caddy's JSON config, but it isn't valid JSON, so HOPS only picked out the addresses in its text and couldn't match names to the addresses they forward to. Check the file is complete, or save it from Caddy again."
	FileJSONUnreadableText  = "This file looks like JSON, but it isn't valid JSON, so HOPS only picked out the addresses in its text. Check the file is complete."
	// Task 161: an Nginx Proxy Manager export that isn't valid JSON (said
	// instead of FileJSONUnreadableText), and Caddy's JSON config read with
	// no site in it.
	FileNPMUnreadableText = "This file looks like an Nginx Proxy Manager export, but it isn't valid JSON, so HOPS only picked out the addresses in its text and couldn't match names to the addresses they forward to. Check the file is complete, or export it again."
	FileCaddyNoSitesText  = "HOPS read this file as Caddy's JSON config, but none of its routes names a site by host name or forwards to an address HOPS can read (addresses written as {…} settings or as socket files can't be checked from here)."
)

// FileEntry is one address of the file that didn't become a row, with why.
type FileEntry struct {
	Address string `json:"address"`
	Reason  string `json:"reason,omitempty"`
}

// FileGroupList is one group's addresses: at most maxFileGroupListed of Total.
type FileGroupList struct {
	Total int         `json:"total"`
	Items []FileEntry `json:"items"`
}

// maxFileGroupListed: the most addresses of one group the results page lists.
const maxFileGroupListed = 500

// FileCheckNotes is what one file check said, kept with it so its results
// page says it: Upload is what the file held, Summary nil until the check
// has ended, Groups (when asked for) each group's addresses.
type FileCheckNotes struct {
	Upload  *FileUploadNotes          `json:"upload,omitempty"`
	Summary *FileCheckSummary         `json:"summary,omitempty"`
	Groups  map[string]*FileGroupList `json:"groups,omitempty"`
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

// saveFileCheckNotesSummary keeps a check's counts with it.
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
// nothing was kept for it. withGroups also reads each group's addresses.
func (s *Store) FileCheckNotes(scanID string, withGroups bool) (*FileCheckNotes, error) {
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
	if withGroups && n.Summary != nil {
		g, err := s.fileGroups(scanID)
		if err != nil {
			return nil, fmt.Errorf("read the addresses that aren't rows: %w", err)
		}
		n.Groups = g
	}
	return n, nil
}

// fileGroupEntry is one entry to save, in its group.
type fileGroupEntry struct {
	group string
	FileEntry
}

// saveFileEntries keeps a check's groups (one transaction).
func (s *Store) saveFileEntries(scanID string, entries []fileGroupEntry) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // #nosec G104 -- a no-op after Commit
	stmt, err := tx.Prepare(`INSERT INTO scan_file_entries (scan_id, grp, seq, address, reason) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, e := range entries {
		if _, err := stmt.Exec(scanID, e.group, i, e.Address, e.Reason); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// fileGroups is each group's count and first maxFileGroupListed addresses.
func (s *Store) fileGroups(scanID string) (map[string]*FileGroupList, error) {
	out := map[string]*FileGroupList{}
	for _, g := range FileGroups {
		out[g] = &FileGroupList{Items: []FileEntry{}}
	}
	rows, err := s.db.Query(`SELECT grp, address, reason FROM scan_file_entries WHERE scan_id = ? ORDER BY seq`, scanID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var g string
		var e FileEntry
		if err := rows.Scan(&g, &e.Address, &e.Reason); err != nil {
			return nil, err
		}
		l := out[g]
		if l == nil {
			l = &FileGroupList{Items: []FileEntry{}}
			out[g] = l
		}
		l.Total++
		if len(l.Items) < maxFileGroupListed {
			l.Items = append(l.Items, e)
		}
	}
	return out, rows.Err()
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
