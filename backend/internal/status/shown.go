package status

import (
	"context"
	"errors"
	"net"
	"strconv"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// The words of a check's causes. The badge, Dead links and Check all links make their words from the result's fact
// (fact.go: AdminWords, ViewerWords, DeadLinksWords), which uses these constants. A probe also keeps its words in
// statusCheckResult.shown (shownFail, shownCode), for the Inside HOPS check (frameFailed, frameErrorPage), which says
// the badge's own words for each cause; nothing stores them. A lower-case clause follows the badge's own word
// ("Offline: the site didn't answer, as nothing is listening at that address"); a sentence that starts with a
// capital letter stands alone ("Not checked: …"). The raw error, when no plain cause is known, is in the log, once.
// NotCheckedLead starts every "Not checked: …" sentence, which says why on its own: the badge's tooltip shows it alone,
// with no status word before it (statusTitle.ts reads it from the generated lists, R28).
const NotCheckedLead = "Not checked:"

const (
	shownNotChecked    = NotCheckedLead + " only web (http:// or https://) and SSH addresses can be checked. Edit the tile and check its address."
	shownBadAddress    = NotCheckedLead + " this tile's address isn't valid. Edit the tile and check its address."
	shownBlocked       = NotCheckedLead + " HOPS never contacts this kind of address, for safety."
	shownRedirectBlock = "it sent HOPS on to an address HOPS never checks"
	shownUnknown       = "couldn't connect. " + plainerr.LogsHaveReason
	shownReadFailed    = "the page started to load, then the connection broke"
	// The badge's words for a connection that failed in a known way (shownFail): Offline: <words>. The same words are
	// the Inside HOPS check's reason (frameFailed), and Discovery and syslog say each cause in the same phrase
	// (plainerr's Net… words): one plain wording per cause, with no network term (reviews R26-5, R27-2).
	shownRefused     = "the site didn't answer, as " + plainerr.NetNothingListening
	shownReset       = "the site " + plainerr.NetCutOff
	shownUnreachable = plainerr.NetCantReach
	// shownSecretLeftOut ends a signed-in admin's words when the site answered and the answer isn't up, for a tile whose
	// address holds a password or key, which the check leaves out (Fact.AdminWords; Task 8.47): that can be why.
	shownSecretLeftOut = "HOPS leaves a password or key in a tile's address out of its checks, so the site may have asked it to sign in."
	// ShownMustContainMiss is the badge text when a page lacks the text the
	// tile looks for; a signed-out viewer sees a plain "Offline" instead.
	ShownMustContainMiss = "the page doesn't contain the text this tile looks for (edit the tile › Status check › Page must contain)"
)

// shownTimedOut is the badge text for a check that ran out of time.
func shownTimedOut(timeout time.Duration) string {
	return "no answer within " + hopstime.DurationWords(timeout)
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
	case plainerr.ConnRefused(err):
		return causeRefused
	case plainerr.ConnReset(err):
		return causeReset
	case plainerr.HostUnreachable(err):
		return causeHostUnreachable
	case plainerr.NetUnreachable(err):
		return causeNetUnreachable
	}
	return causeUnknown
}

// shownFail is the badge text for a request that failed before any answer,
// and whether it is a known plain cause (false: the raw error should be
// logged, as the text points to Settings › Logs). The Inside HOPS check says
// it (frameFailed); the badge's own words come from the fact (Fact.AdminWords).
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
// "" when it is up with nothing to say. The Inside HOPS check says it
// (frameErrorPage); the badge's own words come from the fact (Fact.AdminWords).
func shownCode(code int, status string, custom bool) string {
	if status != "up" {
		return codeWords(code, custom)
	}
	if !custom && (code == 401 || code == 403) {
		return "asks for a sign-in (" + strconv.Itoa(code) + ")"
	}
	return ""
}
