package discovery

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Discovery lists only web pages a person can open (Task 114). An address
// that answered with anything else (a 405, a JSON or SOAP answer, an empty
// page, a port that doesn't speak HTTP) is not a result: it is left out, and
// its address, port and reason are kept (scan_left_out), so Settings ›
// Discovery › Diagnostics shows each one. Nothing is dropped without a
// reason. Recognised apps (a detector's match) keep their own rules.

// LeftOut is one address a scan or file check found answering but didn't
// list, with why, in words.
type LeftOut struct {
	ID        string `json:"id"`
	ScanID    string `json:"scanId"`
	Host      string `json:"host"`
	Hostname  string `json:"hostname,omitempty"`
	Port      int    `json:"port"`
	URL       string `json:"url,omitempty"`
	Reason    string `json:"reason"`
	CreatedAt string `json:"createdAt"`
}

// Reasons an answer isn't listed.
const (
	leftOutNotHTTP     = "The port is open, but it didn't answer as a web page"
	leftOutData        = "Answered with data, not a web page"
	leftOutEmpty       = "Answered with an empty page"
	leftOutDefaultPage = "Answered with a web server's default page, not an app"
	leftOutRedirect    = "Sends visitors to another address (%s), which HOPS doesn't follow"
)

// leftOutStatus: an answer whose status isn't a page to use.
func leftOutStatus(status int) string {
	if t := http.StatusText(status); t != "" {
		return fmt.Sprintf("Answered, but not with a web page (%d %s)", status, t)
	}
	return fmt.Sprintf("Answered, but not with a web page (HTTP %d)", status)
}

// isHTMLAnswer: the body is a web page: sent as HTML with something in it,
// or clearly HTML whatever its type says.
func isHTMLAnswer(snap *HTTPSnapshot) bool {
	if len(strings.TrimSpace(string(snap.Body))) == 0 {
		return false
	}
	ct := strings.ToLower(strings.TrimSpace(snap.Headers["content-type"]))
	if i := strings.Index(ct, ";"); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	return ct == "text/html" || ct == "application/xhtml+xml" || looksLikeHTML(snap.Body)
}

// WebPageProblem says why an answer is not a web page a person can use, or
// "" when it is one:
//   - a 2xx with an HTML body;
//   - a sign-in page: a 401 or 403 with an HTML body, or a 401 with a
//     WWW-Authenticate header (the browser shows its own sign-in box).
//
// A redirect is never a page itself: the caller follows a redirect on the
// same host first (its own rule) and asks again of where it landed.
func WebPageProblem(snap *HTTPSnapshot) string {
	if snap == nil {
		return leftOutNotHTTP
	}
	s := snap.Status
	switch {
	case s == http.StatusUnauthorized && snap.Headers["www-authenticate"] != "":
		return ""
	case s >= 200 && s < 300, s == http.StatusUnauthorized, s == http.StatusForbidden:
		if isHTMLAnswer(snap) {
			return ""
		}
		if s >= 200 && s < 300 {
			if len(strings.TrimSpace(string(snap.Body))) == 0 {
				return leftOutEmpty
			}
			return leftOutData
		}
		return leftOutStatus(s)
	case s >= 300 && s < 400:
		loc := strings.TrimSpace(snap.Headers["location"])
		if loc == "" {
			return leftOutStatus(s)
		}
		return fmt.Sprintf(leftOutRedirect, loc)
	}
	return leftOutStatus(s)
}

// InsertLeftOut records an address left out of a scan's results.
func (s *Store) InsertLeftOut(l *LeftOut) error {
	if l.ID == "" {
		l.ID = newID()
	}
	_, err := s.db.Exec(`INSERT INTO scan_left_out (id, scan_id, host, hostname, port, url, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.ScanID, l.Host, l.Hostname, l.Port, l.URL, l.Reason, time.Now().UTC().Format(time.RFC3339))
	return err
}

// ListLeftOut is every address left out, the latest per address and port
// across all scans, newest first (as ListUnidentifiedResults). One a later
// scan listed (it now answers with a page) isn't shown.
func (s *Store) ListLeftOut() ([]*LeftOut, error) {
	rows, err := s.db.Query(`
		SELECT id, scan_id, host, hostname, port, url, reason, created_at
		FROM (
			SELECT *, ROW_NUMBER() OVER (PARTITION BY host, port ORDER BY created_at DESC, rowid DESC) AS rn
			FROM scan_left_out
		) l
		WHERE rn = 1 AND NOT EXISTS (
			SELECT 1 FROM scan_results r WHERE r.host = l.host AND r.port = l.port AND r.created_at > l.created_at)
		ORDER BY created_at DESC, host, port`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*LeftOut{}
	for rows.Next() {
		l := &LeftOut{}
		if err := rows.Scan(&l.ID, &l.ScanID, &l.Host, &l.Hostname, &l.Port, &l.URL, &l.Reason, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
