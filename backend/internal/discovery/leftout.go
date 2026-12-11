package discovery

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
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

// Reasons an answer isn't listed.
const (
	leftOutNotHTTP     = "The port is open, but it didn't answer as a web page"
	leftOutTimeout     = "The port is open, but it didn't answer in time"
	leftOutTLS         = "The port is open, but its secure (https) connection failed"
	leftOutData        = "Answered with data, not a web page"
	leftOutEmpty       = "Answered with an empty page"
	leftOutDefaultPage = "Answered with a web server's default page, not an app"
	leftOutUnfinished  = "The page didn't finish loading: %s"
	// leftOutRedirect: where it sends visitors is named by host and port
	// only (redirectTarget), never with a path or the part after "?".
	leftOutRedirect     = "Sends visitors to %s. HOPS doesn't open pages on another address."
	leftOutRedirectDead = "Sends visitors to another page on this address, which didn't answer (%s)"
	leftOutRedirectOdd  = "Sends visitors to another page, which HOPS doesn't open"
	// leftOutTwoHops is the file check's words for the same case.
	leftOutTwoHops = "Keeps sending visitors to another page (more than once)"
	// leftOutRedirectSameHost: a redirect to the same machine on another port
	// or scheme (http to https), named in full, with its port (Task 118).
	leftOutRedirectSameHost = "Sends visitors to %s (port %d), which HOPS checks on its own."
	// leftOutRedirectSameHostClosed: as above, to a port this scan didn't find
	// open (closed, or not one the scan checks).
	leftOutRedirectSameHostClosed = "Sends visitors to %s (port %d), which this scan didn't find open."
	// leftOutHostOutOfTime: the machine's time ran out before HOPS could
	// judge the port (Task 118).
	leftOutHostOutOfTime = "HOPS ran out of time checking this address, so it couldn't tell whether this is a web page."
	// leftOutUnjudged: an open port nothing judged, though the machine had
	// time left (a safety net: never expected).
	leftOutUnjudged = "HOPS couldn't finish checking this port, so it couldn't tell whether this is a web page."
)

// tookTooLong: a left-out reason that a fetch timing out gave.
func tookTooLong(l *scanfacts.LeftOut) bool {
	return l.Reason == scanfacts.LeftOutTimeout || l.Reason == scanfacts.LeftOutRedirectDead && l.FetchFailure == scanfacts.FetchTooLong
}

// leftOutStatus: an answer whose status isn't a page to use.
func leftOutStatus(status int) string {
	if t := http.StatusText(status); t != "" {
		return fmt.Sprintf("Answered, but not with a web page (%d %s)", status, t)
	}
	return fmt.Sprintf("Answered, but not with a web page (HTTP %d)", status)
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

// fetchFailWords is fetchFailure in the words the file check's groups still keep in the old store (until its
// entries move to the tables, phase 3.7a's file step, which deletes this).
func fetchFailWords(err error) string {
	switch fetchFailure(err) {
	case scanfacts.FetchTooLong:
		return "it took too long"
	case scanfacts.FetchClosed:
		return "the server closed the connection"
	case scanfacts.FetchTLS:
		return "the secure (https) connection failed"
	}
	return "the server didn't answer properly"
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

// pageProblemText is WebPageProblem in the sentences the file check's groups still keep in the old store (until
// its entries move to the tables, phase 3.7a's file step, which deletes this and its sentences).
func pageProblemText(snap *HTTPSnapshot) string {
	if snap == nil {
		return leftOutNotHTTP
	}
	s := snap.Status
	if browserSignIn(snap) {
		return ""
	}
	switch {
	case s >= 200 && s < 300, s == http.StatusUnauthorized, s == http.StatusForbidden:
		if isHTMLAnswer(snap) {
			if isHTTPNoise(snap) {
				return leftOutDefaultPage
			}
			return ""
		}
		if snap.BodyErr != nil {
			return fmt.Sprintf(leftOutUnfinished, fetchFailWords(snap.BodyErr))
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
		if t := redirectTarget(loc); t != "" {
			return fmt.Sprintf(leftOutRedirect, t)
		}
		return leftOutRedirectOdd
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
