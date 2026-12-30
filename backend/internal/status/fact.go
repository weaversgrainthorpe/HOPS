package status

import (
	"errors"
	"strconv"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A status check's result is kept as a fact: what the probe found (one of store.StatusOutcomes) and the answer's
// code when it answered (owner, 2026-11-28: "Store only the outcome"; 2026-12-14: the list holds every cause the
// checker tells apart). Up, down or error, and every word a reader is shown, are made here from the fact and the
// tile as it is now: its wait in effect and whether it has its own up codes. This is the one way (no converter): the
// old stored badge text and its re-matching for signed-out viewers are gone (phase 3.10 b4b).

// Fact is what tile_status keeps of a check: store.Result's Outcome and HTTPCode, or store.TileStatus's.
type Fact struct {
	Outcome  string
	HTTPCode int // 0: none (only ok and code carry one)
	// SentTo: the connection failed where the tile's own address sent the check on to (a redirect): that place
	// (scheme, host and port), so the words name it, never the tile's own address (Task 5.A8b, W2).
	SentTo string
}

// sentToCause: a cause a redirect's target can have, so the words name where the tile's address sends visitors
// (store's tile_status rule: sent_to only on these outcomes).
func sentToCause(c failCause) bool {
	switch c {
	case causeTimeout, causeRefused, causeReset, causeHostUnreachable, causeNetUnreachable, causeNameNotFound,
		causeNameLookup, causeReadFailed, causeUnknown:
		return true
	}
	return false
}

// causeOutcomes is the outcome each cause of a failure is kept as.
var causeOutcomes = map[failCause]string{
	causeUnknown:          store.OutcomeUnknown,
	causeTimeout:          store.OutcomeTimeout,
	causeBlocked:          store.OutcomeBlocked,
	causeNameNotFound:     store.OutcomeName,
	causeNameLookup:       store.OutcomeNameLookup,
	causeRefused:          store.OutcomeRefused,
	causeReset:            store.OutcomeReset,
	causeHostUnreachable:  store.OutcomeUnreachable,
	causeNetUnreachable:   store.OutcomeUnreachable,
	causeNotWeb:           store.OutcomeNotWeb,
	causeBadAddress:       store.OutcomeBadAddress,
	causeRedirectBlocked:  store.OutcomeRedirectBlocked,
	causeTooManyRedirects: store.OutcomeTooManyRedirects,
	causeRedirectNotWeb:   store.OutcomeRedirectNotWeb,
	causeReadFailed:       store.OutcomeReadFailed,
	causeTextMissing:      store.OutcomeTextMissing,
}

// factOf is the one way a probe's result becomes the fact kept of it: a failure's cause, else the answer judged by
// the tile's codes (ok when it counts as up, code when not, the code kept either way), else ok (an SSH port that
// took the connection). A failure that names no cause is kept as unknown, never as up. Only a real probe's result is
// a fact.
func factOf(res statusCheckResult) Fact {
	if o, ok := causeOutcomes[res.cause]; ok {
		return Fact{Outcome: o, SentTo: res.sentTo}
	}
	switch {
	case res.httpCode != 0 && res.status == "up":
		return Fact{Outcome: store.OutcomeOK, HTTPCode: res.httpCode}
	case res.httpCode != 0:
		return Fact{Outcome: store.OutcomeCode, HTTPCode: res.httpCode}
	case res.status == "up":
		return Fact{Outcome: store.OutcomeOK}
	}
	return Fact{Outcome: store.OutcomeUnknown}
}

// requestCause is a failed request's cause: a refused redirect first (one to an address HOPS never contacts, one too
// many, one to a non-web address), else its network cause (failCauseOf).
func requestCause(err error, redirected bool) failCause {
	if redirected && errors.Is(err, netguard.ErrBlocked) {
		return causeRedirectBlocked
	}
	c := failCauseOf(err)
	if c == causeUnknown {
		switch {
		case errors.Is(err, errTooManyRedirects):
			return causeTooManyRedirects
		case errors.Is(err, errRedirectNotWeb):
			return causeRedirectNotWeb
		}
	}
	return c
}

// Status is up, down or error, from the fact alone: ok is up (a 401 or 403 too: the service answers, it wants a
// sign-in first); an answer that isn't up is an error for a 4xx and down for anything else; the "Not checked"
// outcomes (not a web or SSH address, a bad address, an address HOPS never contacts) are errors; every other failure
// is down.
func (f Fact) Status() string {
	switch f.Outcome {
	case store.OutcomeOK:
		return "up"
	case store.OutcomeCode:
		if f.HTTPCode >= 400 && f.HTTPCode < 500 {
			return "error"
		}
		return "down"
	case store.OutcomeNotWeb, store.OutcomeBadAddress, store.OutcomeBlocked:
		return "error"
	}
	return "down"
}

// standsAlone: the outcomes whose words are shown without the badge's status word: the "Not checked: …" sentences.
// "HOPS can't reach that address …" follows "Offline:" as every other failed connection does (b4w B2: it was shown
// alone, as its words start with a capital).
func (f Fact) standsAlone() bool {
	switch f.Outcome {
	case store.OutcomeNotWeb, store.OutcomeBadAddress, store.OutcomeBlocked:
		return true
	}
	return false
}

// What an admin could check or do about a failed check (b4w B2, R29): short, after the cause, in the tile dialog's
// own names. A signed-out viewer can do none of it, so their words keep to the cause (ViewerWords).
const (
	adminServiceNext = "check that the service is running"
	adminWorkingNext = "check that the service is working"
	adminAddressNext = "edit the tile and check its address"
	adminTimeoutNext = adminServiceNext + ", or give it longer (edit the tile › Status check › Wait for an answer for)"
	adminRefusedNext = adminServiceNext + ", and the port in the tile's address"
	adminBehindNext  = "check that the service behind it is running"
	adminReachNext   = plainerr.ReachNext
	adminNameNext    = "edit the tile and check the name in its address"
	adminLookupNext  = plainerr.LookupNext
	adminBlockedNext = "Edit the tile and change its address, or turn its status check Off."
)

// adminNext is what an admin could check or do after the cause's words; "" when the words already say it (a tile's
// own list or text, a "Not checked" sentence that says it, the log's reason) or there is nothing to do (up).
func (f Fact) adminNext(tile store.CheckedTile) string {
	switch f.Outcome {
	case store.OutcomeCode:
		switch {
		case len(tile.Rules.UpCodes) > 0 && f.HTTPCode <= configdoc.MaxUpCode:
			return "" // the words name the tile's own list
		case f.HTTPCode == 502 || f.HTTPCode == 504:
			return adminBehindNext
		case f.HTTPCode >= 400 && f.HTTPCode < 500:
			return adminAddressNext
		}
		return adminWorkingNext
	case store.OutcomeTimeout:
		return adminTimeoutNext
	case store.OutcomeRefused:
		return adminRefusedNext
	case store.OutcomeReset, store.OutcomeReadFailed:
		return adminServiceNext
	case store.OutcomeUnreachable:
		return adminReachNext
	case store.OutcomeName:
		return adminNameNext
	case store.OutcomeNameLookup:
		return adminLookupNext
	case store.OutcomeTooManyRedirects, store.OutcomeRedirectNotWeb, store.OutcomeRedirectBlocked:
		return adminAddressNext
	}
	return ""
}

// AdminWords is the badge's words for a signed-in admin, after the badge's own word ("Offline: <words>"), or a
// "Not checked: …" sentence of its own; "" when it is up with nothing to say. tile is the tile as it is now: its
// wait in effect gives "no answer within N seconds", its own up codes change what an answer's code means, and a password or key
// in its address, which the check left out, is said last when the site answered and the answer isn't up (secretLeftOut).
func (f Fact) AdminWords(tile store.CheckedTile) string {
	w := f.adminCauseWords(tile)
	if f.secretLeftOut(tile) {
		return w + ". " + shownSecretLeftOut
	}
	return w
}

// secretLeftOut: the check asked for the tile's address without the password or key it holds, the site answered and the
// answer isn't up, so leaving it out can be why. Any other outcome gets no sentence: where nothing answered, or the
// place the site sent HOPS on to failed (SentTo), the site can't have asked for a sign-in. Nor does an SSH address,
// whose check only connects and sends nothing.
func (f Fact) secretLeftOut(tile store.CheckedTile) bool {
	if f.SentTo != "" || isSSH(tile.URL) {
		return false
	}
	switch f.Outcome {
	case store.OutcomeCode, store.OutcomeTextMissing, store.OutcomeTooManyRedirects, store.OutcomeRedirectBlocked,
		store.OutcomeRedirectNotWeb:
		_, removed := configdoc.StripURLSecrets(tile.URL)
		return removed
	}
	return false
}

// adminCauseWords is the cause and what an admin could check or do about it.
func (f Fact) adminCauseWords(tile store.CheckedTile) string {
	if f.SentTo != "" {
		return "the site " + plainerr.SentOnWords(f.SentTo, f.sentOnCause(), f.causeWords(tile))
	}
	w := f.causeWords(tile)
	if f.Outcome == store.OutcomeBlocked {
		return w + " " + adminBlockedNext
	}
	if next := f.adminNext(tile); next != "" {
		return w + "; " + next
	}
	return w
}

// sentOnCause is why the place a redirect sent the check to didn't answer, for the words Look up shares
// (plainerr.SentOnWords); for the outcomes sentToCause allows.
func (f Fact) sentOnCause() plainerr.SentOnCause {
	switch f.Outcome {
	case store.OutcomeTimeout:
		return plainerr.SentOnTimeout
	case store.OutcomeRefused:
		return plainerr.SentOnRefused
	case store.OutcomeReset:
		return plainerr.SentOnCutOff
	case store.OutcomeUnreachable:
		return plainerr.SentOnUnreachable
	case store.OutcomeName:
		return plainerr.SentOnNameNotFound
	case store.OutcomeNameLookup:
		return plainerr.SentOnNameNotLookedUp
	case store.OutcomeReadFailed:
		return plainerr.SentOnReadFailed
	}
	return plainerr.SentOnUnknown
}

// shownViewerSentTo is a signed-out viewer's words when the place a redirect sent the check to didn't answer: true,
// without the address (Task 5.A8b, W2).
const shownViewerSentTo = "the site sends visitors to another address, which didn't answer"

// causeWords is the cause alone, what the check found, with nothing to do. It names the tile's own wait and list of
// codes, so a signed-out viewer's words are made from it only where it can't (ViewerWords).
func (f Fact) causeWords(tile store.CheckedTile) string {
	custom := len(tile.Rules.UpCodes) > 0
	switch f.Outcome {
	case store.OutcomeOK:
		if !custom && (f.HTTPCode == 401 || f.HTTPCode == 403) {
			return "asks for a sign-in (" + strconv.Itoa(f.HTTPCode) + ")"
		}
		return ""
	case store.OutcomeCode:
		return codeWords(f.HTTPCode, custom)
	case store.OutcomeTimeout:
		wait := time.Duration(tile.TimeoutSeconds) * time.Second
		if wait <= 0 {
			wait = 10 * time.Second // the checker's own wait when none is in effect
		}
		return shownTimedOut(wait)
	case store.OutcomeRefused:
		return shownRefused
	case store.OutcomeReset:
		return shownReset
	case store.OutcomeUnreachable:
		return shownUnreachable
	case store.OutcomeName:
		return plainerr.NetNameNotFound
	case store.OutcomeNameLookup:
		return plainerr.NetNameNotLookedUp
	case store.OutcomeTextMissing:
		return ShownMustContainMiss
	case store.OutcomeNotWeb:
		return shownNotChecked
	case store.OutcomeBadAddress:
		return shownBadAddress
	case store.OutcomeBlocked:
		return shownBlocked
	case store.OutcomeRedirectBlocked:
		return shownRedirectBlock
	case store.OutcomeReadFailed:
		return shownReadFailed
	case store.OutcomeTooManyRedirects:
		return shownTooManyRedirects
	case store.OutcomeRedirectNotWeb:
		return shownRedirectNotWeb
	}
	// unknown, and a certificate problem (which the checker never stops at): the reason is in Settings › Logs.
	return shownUnknown
}

// codeWords is an answer's words when its code doesn't count as up. The tile's own list is named only for a code the
// list could hold: a code over 599 can't be added to it, so its words don't point there (DDL review 2, #5).
func codeWords(code int, custom bool) string {
	c := strconv.Itoa(code)
	if custom && code <= configdoc.MaxUpCode {
		return "it answered " + c + `, which isn't in this tile's "Only these answer codes" list`
	}
	switch code {
	case 404:
		return "page not found (404)"
	case 500:
		return "the service hit a problem (500)"
	case 502:
		return "the service behind it isn't answering (502)"
	case 503:
		return "the service says it's unavailable (503)"
	case 504:
		return "the service behind it didn't answer in time (504)"
	}
	return "it answered with error code " + c
}

// Words of the redirects HOPS stopped at, the cause known (phase 3.10 b4: they said "couldn't connect", with the
// reason in Settings › Logs).
const (
	shownTooManyRedirects = plainerr.SentOnTooOften
	shownRedirectNotWeb   = plainerr.SentOnNotWeb
)

// shownPublicFailed is a signed-out viewer's words for a failure whose words could say where the tile points.
const shownPublicFailed = "couldn't connect"

// shownViewerNotChecked is a signed-out viewer's words for a tile HOPS didn't contact (not a web or SSH address, an
// address that isn't valid, one HOPS never contacts): true, without saying which (phase 3.10 b4: it was
// "Answering with an error: couldn't connect", though nothing was contacted).
const shownViewerNotChecked = NotCheckedLead + " HOPS doesn't check this tile's address."

// shownViewerTimedOut is a signed-out viewer's words for a check that ran out of time: never how long the wait was, as
// it may be the tile's own.
const shownViewerTimedOut = "no answer in time"

// ViewerWords is the badge's words for a signed-out viewer, never a status rule of the tile's own (R17; Task 7.27): the
// admin's words when they carry no address or rule (a failed connection's plain cause, a redirect HOPS stopped at, a page that
// broke off partway: phase 3.10 b4b, HOPS did connect, so "couldn't connect" wasn't true); what an answer's code means
// on a tile with no list of its own; "no answer in time" with no number; none for a "Page must contain" miss, or for a
// code only the tile's own list makes a failure (the tile's rule isn't hinted at); "Not checked: …" for a tile HOPS didn't contact; "couldn't
// connect" for a failure whose cause is only in Settings › Logs.
func (f Fact) ViewerWords(tile store.CheckedTile) string {
	if f.SentTo != "" {
		return shownViewerSentTo
	}
	switch f.Outcome {
	case store.OutcomeTextMissing:
		return ""
	case store.OutcomeCode:
		if status, _ := judgeHTTP(f.HTTPCode); status == "up" {
			return ""
		}
		return codeWords(f.HTTPCode, false)
	case store.OutcomeTimeout:
		return shownViewerTimedOut
	case store.OutcomeOK, store.OutcomeRefused, store.OutcomeReset, store.OutcomeUnreachable, store.OutcomeName,
		store.OutcomeNameLookup, store.OutcomeTooManyRedirects, store.OutcomeRedirectNotWeb, store.OutcomeRedirectBlocked,
		store.OutcomeReadFailed:
		return f.causeWords(tile)
	case store.OutcomeNotWeb, store.OutcomeBadAddress, store.OutcomeBlocked:
		return shownViewerNotChecked
	}
	return shownPublicFailed
}

// DeadLinksWords is a failing tile's words in the Dead links report's "Last error" and Check all links' rows: the
// badge's status word and the admin's words, or words that stand alone (standsAlone); "" for a tile that is up.
func (f Fact) DeadLinksWords(tile store.CheckedTile) string {
	switch {
	case f.Status() == "up":
		return ""
	case f.standsAlone():
		return f.AdminWords(tile)
	case f.Status() == "error":
		return "Answering with an error: " + f.AdminWords(tile)
	}
	return "Offline: " + f.AdminWords(tile)
}
