package status

import (
	"context"
	"errors"
	"net"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// The text a tile's status badge shows (status_cache.detail, served by
// /api/status): plain words, never a Go error. A lower-case clause follows
// the badge's own word ("Offline: the site didn't answer, as nothing is listening at that address"); a
// sentence that starts with a capital letter stands alone ("Not checked: …").
// The Dead links report's "Last error" (status_failing.last_error) is the same
// words with the status word (reportWords); the raw error, when no plain cause
// is known, is in the log, once.
//
// Replaced by Fact (fact.go): a result is kept as a fact and its words are made from it for each reader. shown's
// text, PublicDetail and reportWords go when their callers move to the tables (phase 3.10 b3/b4), or at 3.12; the
// word constants here stay, as Fact's words.
const (
	shownNotChecked    = "Not checked: only web (http:// or https://) and SSH addresses can be checked. Edit the tile and check its address."
	shownBadAddress    = "Not checked: this tile's address isn't valid. Edit the tile and check its address."
	shownBlocked       = "Not checked: HOPS never contacts this kind of address, for safety."
	shownRedirectBlock = "it sent HOPS on to an address HOPS never checks"
	shownUnknown       = "couldn't connect. " + plainerr.LogsHaveReason
	shownReadFailed    = "the page started to load, then the connection broke"
	// The badge's words for a connection that failed in a known way (shownFail): Offline: <words>. The same words are
	// the Inside HOPS check's reason (frameFailed), and Discovery and syslog say each cause in the same phrase
	// (plainerr's Net… words): one plain wording per cause, with no network term (reviews R26-5, R27-2).
	shownRefused     = "the site didn't answer, as " + plainerr.NetNothingListening
	shownReset       = "the site " + plainerr.NetCutOff
	shownUnreachable = plainerr.NetCantReach
	// ShownMustContainMiss is the badge text when a page lacks the text the
	// tile looks for; a signed-out viewer sees a plain "Offline" instead.
	ShownMustContainMiss = "the page doesn't contain the text this tile looks for (edit the tile › Status check › Page must contain)"
)

// shownTimedOut is the badge text for a check that ran out of time.
func shownTimedOut(timeout time.Duration) string {
	return "no answer in " + strconv.Itoa(int(timeout/time.Second)) + " s"
}

// failCause is the one classification of a failed check, shared by the
// badge text (shownFail), the Reason filter of Check all links (scanKind) and
// the fact kept of it (factOf). causeNone: the check didn't fail.
type failCause int

const (
	causeNone failCause = iota
	causeUnknown
	causeTimeout
	causeBlocked
	causeNameNotFound
	causeNameLookup
	causeRefused
	causeReset
	causeHostUnreachable
	causeNetUnreachable
	// Failures before or after the request itself (checkEntryCtx, checkTCP, requestCause).
	causeNotWeb
	causeBadAddress
	causeRedirectBlocked
	causeTooManyRedirects
	causeRedirectNotWeb
	causeReadFailed
	causeTextMissing
	causeEnd // not a cause: the end of the list, for tests
)

// failCauseOf classifies a failed request's error by its network cause
// (requestCause adds the redirect refusals).
func failCauseOf(err error) failCause {
	var ne net.Error
	var dns *net.DNSError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return causeTimeout
	case errors.Is(err, netguard.ErrBlocked):
		return causeBlocked
	case errors.As(err, &dns):
		if dns.IsNotFound {
			return causeNameNotFound
		}
		return causeNameLookup
	case errors.Is(err, syscall.ECONNREFUSED):
		return causeRefused
	case errors.Is(err, syscall.ECONNRESET):
		return causeReset
	case errors.Is(err, syscall.EHOSTUNREACH):
		return causeHostUnreachable
	case errors.Is(err, syscall.ENETUNREACH):
		return causeNetUnreachable
	}
	return causeUnknown
}

// shownFail is the badge text for a request that failed before any answer,
// and whether it is a known plain cause (false: the raw error should be
// logged, as the text points to Settings › Logs). Replaced by requestCause
// (the cause) and Fact.AdminWords (the words); it goes with shown's text.
func shownFail(err error, timeout time.Duration) (string, bool) {
	switch failCauseOf(err) {
	case causeTimeout:
		return shownTimedOut(timeout), true
	case causeBlocked:
		return shownBlocked, true
	case causeNameNotFound:
		return plainerr.NetNameNotFound, true
	case causeNameLookup:
		return plainerr.NetNameNotLookedUp, true
	case causeRefused:
		return shownRefused, true
	case causeReset:
		return shownReset, true
	case causeHostUnreachable, causeNetUnreachable:
		return shownUnreachable, true
	}
	return shownUnknown, false
}

// shownCode is the badge text for an answer judged by its code (judgeRules);
// "" when it is up with nothing to say. Replaced by Fact.AdminWords; it goes
// with shown's text.
func shownCode(code int, status string, custom bool) string {
	c := strconv.Itoa(code)
	if custom {
		if status == "up" {
			return ""
		}
		return "it answered " + c + `, which isn't in this tile's "Only these answer codes" list`
	}
	switch {
	case status == "up" && (code == 401 || code == 403):
		return "asks for a sign-in (" + c + ")"
	case status == "up":
		return ""
	case code == 404:
		return "page not found (404)"
	case code == 500:
		return "the service hit a problem (500)"
	case code == 502:
		return "the service behind it isn't answering (502)"
	case code == 503:
		return "the service says it's unavailable (503)"
	case code == 504:
		return "the service behind it didn't answer in time (504)"
	}
	return "it answered with error code " + c
}

// publicShownRe matches the badge texts that carry no address: a signed-out
// viewer may see them as they are.
var publicShownRe = regexp.MustCompile(`^(no answer in \d+ s|asks for a sign-in \(\d+\)|page not found \(404\)|the service [^()]* \(5\d\d\)|it answered with error code \d+|it answered \d+, which isn't in this tile's "Only these answer codes" list|` +
	regexp.QuoteMeta(plainerr.NetNameNotFound) + `|` + regexp.QuoteMeta(plainerr.NetNameNotLookedUp) + `|` + regexp.QuoteMeta(shownRefused) +
	`|` + regexp.QuoteMeta(shownReset) + `|` + regexp.QuoteMeta(shownUnreachable) + `)$`)

// PublicDetail is a badge text as a signed-out viewer may see it: a fixed
// text with no address as it is, "" (a plain status, no detail) for a "page
// must contain" miss (the rule isn't hinted at), anything else "couldn't
// connect". Replaced by Fact.ViewerWords, which makes the words from the fact
// instead of matching stored text; it goes when /api/status moves (b4).
func PublicDetail(detail string) string {
	if detail == ShownMustContainMiss {
		return ""
	}
	if publicShownRe.MatchString(detail) {
		return detail
	}
	return "couldn't connect"
}

// reportWords is a failed check's words in Check all links' rows and the Dead links report's "Last error": the badge's
// status word and its words, or a "Not checked: …" sentence alone (review R27-1: never the raw error). Replaced by
// Fact.DeadLinksWords; it goes when Check all links and Dead links move (b3/b4).
func reportWords(res statusCheckResult) string {
	shown := res.shown
	if shown == "" {
		shown = shownUnknown
	}
	if first := shown[0]; first >= 'A' && first <= 'Z' {
		return shown
	}
	if res.status == "error" {
		return "Answering with an error: " + shown
	}
	return "Offline: " + shown
}
