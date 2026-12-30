package plainerr

import "net/url"

// A site whose own address answers by sending visitors to another place, which doesn't answer: one wording wherever it
// is said (tenet 12; Task 6.1, R5-4): the tile's status words and Look up. Each caller tells which SentOnCause it is.

// SentOnCause is why the place a site sends visitors to couldn't be opened.
type SentOnCause int

const (
	SentOnUnknown         SentOnCause = iota // HOPS can't name the cause
	SentOnTimeout                            // no answer in time
	SentOnRefused                            // nothing is listening there
	SentOnCutOff                             // the connection was cut off
	SentOnClosedNoAnswer                     // the connection was closed without an answer
	SentOnUnreachable                        // no way to its address from HOPS's computer
	SentOnNameNotFound                       // there is no such name
	SentOnNameNotLookedUp                    // its name couldn't be asked for (the name server didn't answer, say)
	SentOnReadFailed                         // the connection broke partway through the page
	SentOnPlainHTTP                          // it answers http://, and the site sends visitors to https://
	SentOnNotSecure                          // it answers, but no secure connection could be set up
	SentOnCertNotValid                       // it is on the internet, and its security certificate isn't valid
)

// The next steps after those words, in the words the same step has elsewhere.
const (
	SentOnAddressNext = "check the address the site sends visitors to, in the site's own settings"
	sentOnServiceNext = "check that the service at that address is running"
	// ReachNext and LookupNext are what an admin could check when an address can't be reached, and when a name
	// couldn't be looked up.
	ReachNext  = "check that the computer at that address is switched on and connected"
	LookupNext = "check that the computer HOPS runs on can look up names"
)

// SentOnWords is `sends visitors to http://nas.lan:81 (port 81), which didn't answer (nothing is listening at that
// address); check that …`, after the site it is about ("the site", or its address). to is the place (scheme, host and
// port). waited says how long HOPS waited, for a timeout ("no answer within 5 seconds").
func SentOnWords(to string, cause SentOnCause, waited string) string {
	which, next := "", sentOnServiceNext
	switch cause {
	case SentOnTimeout:
		which = "didn't answer (" + waited + ")"
	case SentOnRefused:
		which = "didn't answer (" + NetNothingListening + ")"
	case SentOnCutOff:
		which = NetCutOff
	case SentOnClosedNoAnswer:
		which = "closed the connection without an answer"
	case SentOnUnreachable:
		which, next = "didn't answer ("+NetCantReach+")", ReachNext
	case SentOnNameNotFound:
		which, next = "has a name that couldn't be found", SentOnAddressNext
	case SentOnNameNotLookedUp:
		which, next = "has a name that couldn't be looked up", LookupNext
	case SentOnReadFailed:
		which = "started to send the page, then the connection broke"
	case SentOnPlainHTTP:
		which, next = "answers, but not over https", SentOnAddressNext
	case SentOnNotSecure:
		which, next = "answers, but HOPS couldn't set up a secure (https) connection to it", SentOnAddressNext
	case SentOnCertNotValid:
		which, next = "has a security certificate that isn't valid, so HOPS didn't use its name or icon", SentOnAddressNext
	default:
		return "sends visitors to " + WithPort(to) + ", which HOPS couldn't connect to. " + LogsHaveReason
	}
	return "sends visitors to " + WithPort(to) + ", which " + which + "; " + next
}

// WithPort is a place as those words name it, with its port, as Discovery › Diagnostics says it: "http://nas.lan
// (port 80)", the port the server wrote, else the scheme's own.
func WithPort(to string) string {
	u, err := url.Parse(to)
	if err != nil || u.Host == "" {
		return to
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return to + " (port " + port + ")"
}
