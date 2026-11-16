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
)

// The text a tile's status badge shows (status_cache.detail, served by
// /api/status): plain words, never a Go error. A lower-case clause follows
// the badge's own word ("Offline: nothing answered at this address"); a
// sentence that starts with a capital letter stands alone ("Not checked: …").
// The raw error stays in status_failing.last_error (the Dead links report's
// "Last error") and, when no plain cause is known, in the log.
const (
	shownNotChecked    = "Not checked: only web (http:// or https://) and SSH addresses can be checked. Edit the tile and check its address."
	shownBadAddress    = "Not checked: this tile's address isn't valid. Edit the tile and check its address."
	shownBlocked       = "Not checked: HOPS never checks this kind of address (see Settings › Dashboards › Blocked status checks)."
	shownRedirectBlock = "it sent HOPS on to an address HOPS never checks"
	shownUnknown       = "couldn't connect. Details in Settings › Logs"
	shownReadFailed    = "the page started to load, then the connection broke"
	// ShownMustContainMiss is the badge text when a page lacks the text the
	// tile looks for; a signed-out viewer sees a plain "Offline" instead.
	ShownMustContainMiss = "the page doesn't contain the text this tile looks for (edit the tile › Status check › Page must contain)"
)

// shownTimedOut is the badge text for a check that ran out of time.
func shownTimedOut(timeout time.Duration) string {
	return "no answer in " + strconv.Itoa(int(timeout/time.Second)) + " s"
}

// shownFail is the badge text for a request that failed before any answer,
// and whether it is a known plain cause (false: the raw error should be
// logged, as the text points to Settings › Logs).
func shownFail(err error, timeout time.Duration) (string, bool) {
	var ne net.Error
	var dns *net.DNSError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return shownTimedOut(timeout), true
	case errors.Is(err, netguard.ErrBlocked):
		return shownBlocked, true
	case errors.As(err, &dns):
		if dns.IsNotFound {
			return "the name couldn't be found", true
		}
		return "the name couldn't be looked up", true
	case errors.Is(err, syscall.ECONNREFUSED):
		return "nothing answered at this address (connection refused)", true
	case errors.Is(err, syscall.ECONNRESET):
		return "the connection was cut off (connection reset)", true
	case errors.Is(err, syscall.EHOSTUNREACH):
		return "the address can't be reached (host unreachable)", true
	case errors.Is(err, syscall.ENETUNREACH):
		return "the network can't be reached (network unreachable)", true
	}
	return shownUnknown, false
}

// shownCode is the badge text for an answer judged by its code (judgeRules);
// "" when it is up with nothing to say.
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
var publicShownRe = regexp.MustCompile(`^(no answer in \d+ s|asks for a sign-in \(\d+\)|page not found \(404\)|the service [^()]* \(5\d\d\)|it answered with error code \d+|it answered \d+, which isn't in this tile's "Only these answer codes" list|the name couldn't be (found|looked up)|nothing answered at this address \(connection refused\)|the connection was cut off \(connection reset\)|the (address|network) can't be reached \((host|network) unreachable\))$`)

// PublicDetail is a badge text as a signed-out viewer may see it: a fixed
// text with no address as it is, "" (a plain status, no detail) for a "page
// must contain" miss (the rule isn't hinted at), anything else "couldn't
// connect".
func PublicDetail(detail string) string {
	if detail == ShownMustContainMiss {
		return ""
	}
	if publicShownRe.MatchString(detail) {
		return detail
	}
	return "couldn't connect"
}
