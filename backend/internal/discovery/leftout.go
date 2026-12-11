package discovery

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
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
	// GatewayNote: as Result's, set by the API; never stored.
	GatewayNote string `json:"gatewayNote,omitempty"`
}

// tookTooLong: a left-out reason that a fetch timing out gave.
func tookTooLong(l *scanfacts.LeftOut) bool {
	return l.Reason == scanfacts.LeftOutTimeout || l.Reason == scanfacts.LeftOutRedirectDead && l.FetchFailure == scanfacts.FetchTooLong
}

// maxTargetLen caps how much of a redirect's target is kept or shown.
const maxTargetLen = 100

// redirectTarget is where a Location sends visitors, as host and port only
// (no path, no query: Task 113's rule), capped at maxTargetLen; "" when it
// names no host (a path on the same address) or can't be read.
func redirectTarget(loc string) string {
	u, err := url.Parse(strings.TrimSpace(loc))
	if err != nil || u.Host == "" {
		return ""
	}
	return capText(u.Host, maxTargetLen)
}

// capText cuts s to at most n runes, ending with "…" when cut.
func capText(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// fetchFailure is why a fetch failed, as its kind (scanfacts.FetchFailures).
func fetchFailure(err error) string {
	var recErr tls.RecordHeaderError
	var certErr *tls.CertificateVerificationError
	var alert tls.AlertError
	switch {
	case err == nil:
		return scanfacts.FetchOther
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err) || errors.Is(err, errBodyStalled):
		return scanfacts.FetchTooLong
	case errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) || serverHungUp(err) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		return scanfacts.FetchClosed
	case errors.As(err, &recErr) || errors.As(err, &certErr) || errors.As(err, &alert) || strings.Contains(err.Error(), "tls: "):
		return scanfacts.FetchTLS
	}
	return scanfacts.FetchOther
}

// rootFailReason is why an open port gave no web answer (M1): one that
// timed out or failed its https set-up is said as that, not as "not a web
// page".
func rootFailReason(err error) *scanfacts.LeftOut {
	switch fetchFailure(err) {
	case scanfacts.FetchTooLong:
		return &scanfacts.LeftOut{Reason: scanfacts.LeftOutTimeout}
	case scanfacts.FetchTLS:
		return &scanfacts.LeftOut{Reason: scanfacts.LeftOutTLS}
	}
	return &scanfacts.LeftOut{Reason: scanfacts.LeftOutNotHTTP}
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

// browserSignIn: a 401 whose WWW-Authenticate makes a browser show its own
// sign-in box (Basic, Digest, or Windows sign-in). A Bearer or other token
// scheme is for programs: judged by its body like any other 401.
func browserSignIn(snap *HTTPSnapshot) bool {
	if snap.Status != http.StatusUnauthorized {
		return false
	}
	scheme, _, _ := strings.Cut(strings.TrimSpace(snap.Headers["www-authenticate"]), " ")
	switch strings.ToLower(scheme) {
	case "basic", "digest", "negotiate", "ntlm":
		return true
	}
	return false
}

// WebPageProblem says why an answer is not a web page a person can use, as
// a left-out reason with its values (only the reason's fields set), or nil
// when it is one:
//   - a 2xx with an HTML body;
//   - a sign-in page: a 401 or 403 with an HTML body, or a 401 asking for
//     the browser's own sign-in box (browserSignIn).
//
// Not a page: a web server's default page (isHTTPNoise), and an answer whose
// body stopped partway, unless what arrived was already HTML (a failure to
// read is said as that, never as an empty page). The same rule for scans
// and Sites from a file.
//
// A redirect is never a page itself: the caller follows a redirect on the
// same host first (its own rule) and asks again of where it landed.
func WebPageProblem(snap *HTTPSnapshot) *scanfacts.LeftOut {
	if snap == nil {
		return &scanfacts.LeftOut{Reason: scanfacts.LeftOutNotHTTP}
	}
	s := snap.Status
	if browserSignIn(snap) {
		return nil
	}
	switch {
	case s >= 200 && s < 300, s == http.StatusUnauthorized, s == http.StatusForbidden:
		if isHTMLAnswer(snap) {
			if isHTTPNoise(snap) {
				return &scanfacts.LeftOut{Reason: scanfacts.LeftOutDefaultPage}
			}
			return nil
		}
		if snap.BodyErr != nil {
			return &scanfacts.LeftOut{Reason: scanfacts.LeftOutUnfinished, FetchFailure: fetchFailure(snap.BodyErr)}
		}
		if s >= 200 && s < 300 {
			if len(strings.TrimSpace(string(snap.Body))) == 0 {
				return &scanfacts.LeftOut{Reason: scanfacts.LeftOutEmpty}
			}
			return &scanfacts.LeftOut{Reason: scanfacts.LeftOutData}
		}
		return &scanfacts.LeftOut{Reason: scanfacts.LeftOutStatus, HTTPCode: s}
	case s >= 300 && s < 400:
		loc := strings.TrimSpace(snap.Headers["location"])
		if loc == "" {
			return &scanfacts.LeftOut{Reason: scanfacts.LeftOutStatus, HTTPCode: s}
		}
		if t := redirectTarget(loc); t != "" {
			return &scanfacts.LeftOut{Reason: scanfacts.LeftOutRedirect, Target: t}
		}
		return &scanfacts.LeftOut{Reason: scanfacts.LeftOutRedirectOdd}
	}
	return &scanfacts.LeftOut{Reason: scanfacts.LeftOutStatus, HTTPCode: s}
}

// InsertLeftOut records an address left out of a scan's results.
func (s *Store) InsertLeftOut(l *LeftOut) error {
	if l.ID == "" {
		l.ID = newID()
	}
	_, err := s.db.Exec(`INSERT INTO scan_left_out (id, scan_id, host, hostname, port, url, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.ScanID, l.Host, l.Hostname, l.Port, l.URL, l.Reason, hopstime.Stamp(time.Now()))
	return err
}

// ListLeftOut is one scan's addresses left out, one row per address, port
// and path (a file's sites behind one proxy differ only by path), by host
// and port. They go when the scan is deleted, as its results do.
func (s *Store) ListLeftOut(scanID string) ([]*LeftOut, error) {
	rows, err := s.db.Query(`SELECT id, scan_id, host, hostname, port, url, reason, created_at
		FROM scan_left_out WHERE scan_id = ?`, scanID)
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
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ka, kb := sortKeyForIP(a.Host), sortKeyForIP(b.Host); ka != kb {
			return ka < kb
		}
		if a.Host != b.Host {
			return a.Host < b.Host
		}
		if a.Port != b.Port {
			return a.Port < b.Port
		}
		return a.URL < b.URL
	})
	return out, nil
}

// CountLeftOut is how many addresses a scan left out (its results page
// says so, with a link to Diagnostics).
func (s *Store) CountLeftOut(scanID string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM scan_left_out WHERE scan_id = ?`, scanID).Scan(&n)
	return n, err
}
