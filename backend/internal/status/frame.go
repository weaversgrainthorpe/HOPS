package status

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Whether a site lets HOPS show it Inside HOPS (a tile's "When clicked, open"
// set to Inside HOPS: a window over the dashboard). A site can forbid being
// shown inside another page with its X-Frame-Options or its
// Content-Security-Policy frame-ancestors header; the browser then shows a
// blank window, and the page can't reliably tell. So HOPS asks the site (the
// status checker's own guarded probe, checkEntryCtx, with one GET whose body
// is never read) and reads those two headers of the final answer, the way a
// browser does (the HTML standard's X-Frame-Options check; CSP 3's
// frame-ancestors). And some browsers don't show an http site inside an https page,
// whatever its headers say (httpInHTTPS). Three answers, never collapsed: it opens (as far as HOPS
// can tell), it refuses, or HOPS couldn't check (and why).

// The three answers (FrameVerdict.State).
const (
	FrameOpens   = "opens"
	FrameRefuses = "refuses"
	FrameUnknown = "unknown"
)

// FrameVerdict is the answer for one address.
type FrameVerdict struct {
	State string `json:"state"`
	// MayBlank, with FrameUnknown: some browsers show this site inside HOPS and some leave the window blank (frameMayBlank).
	MayBlank bool `json:"mayBlank,omitempty"`
	// Reason: for FrameUnknown, why HOPS couldn't tell, as a lower-case
	// clause in plain words ("HOPS couldn't reach it: no answer within 10 seconds").
	Reason string `json:"reason,omitempty"`
}

// The reasons HOPS couldn't check, other than an unreachable site: each a clause the page joins with "because"
// ("Couldn't check whether this site opens inside HOPS, because …"). A blocked address is said as on the status
// badge (shown.go), with no Settings page: none covers it.
const (
	frameUnreadable  = "the site's answer couldn't be read"
	frameNotWeb      = "only web addresses (http:// or https://) can be checked"
	frameBadAddress  = "its address isn't valid"
	frameBlocked     = "HOPS never contacts this kind of address, for safety"
	frameRedirBlock  = shownRedirectBlock
	frameTooMany     = plainerr.SentOnTooOften
	frameRedirNotWeb = plainerr.SentOnNotWeb
	frameNoCause     = "HOPS couldn't connect to it (" + plainerr.LogsHaveReason + ")"
)

// frameHTTPInHTTPS is why HOPS can't tell for an http site when HOPS is open over https: Firefox leaves the window blank,
// Chromium shows some of them (by the site's address). A clause the page joins with "because", as the reasons above: the
// one source for the tile dialog, the notice after Save and Check all links now. frameSentToHTTP is the same for an
// https address that sends visitors on to an http one.
const (
	frameHTTPInHTTPS = "its address starts with http:// and you opened HOPS with https://"
	frameSentToHTTP  = "it sends you to an address that starts with http:// and you opened HOPS with https://"
)

// frameMayBlank is the answer for such a site: own is the tile's address.
func frameMayBlank(own *url.URL) FrameVerdict {
	why := frameSentToHTTP
	if own.Scheme == "http" {
		why = frameHTTPInHTTPS
	}
	return FrameVerdict{State: FrameUnknown, MayBlank: true, Reason: why}
}

func frameUnknown(why string) FrameVerdict { return FrameVerdict{State: FrameUnknown, Reason: why} }

// CheckFrame asks the site at rawURL whether it lets the page at hopsOrigin
// ("http://192.168.1.5:8080", the address the admin's browser uses for HOPS)
// show it in a window: one guarded GET (the status checker's client, address
// guard, redirect rules and Global status-check timeout), headers only.
func (c *Checker) CheckFrame(ctx context.Context, rawURL, hopsOrigin string) FrameVerdict {
	if !webAddress(rawURL) {
		return frameUnknown(frameNotWeb)
	}
	timeout := c.settings.Int(settings.KeyStatusCheckTimeoutSeconds)
	res := c.checkEntryCtx(ctx, Entry{URL: rawURL, TimeoutSeconds: timeout, FrameOrigin: hopsOrigin})
	if raw := res.rawLog; raw != "" || (res.frame.State == FrameUnknown && res.status == "down" && res.detail != "") {
		// Its technical cause, once: for no plain cause the reason points to Settings › Logs, and the line is there (as
		// the scan and the status checks log it); for a plain one (nothing listening, no answer in time…) the raw
		// error is there too (fix round 26).
		addr := rawURL
		if u, err := url.Parse(rawURL); err == nil {
			addr = u.Redacted()
		}
		msg := "inside HOPS check: a site failed with no plain cause"
		if raw == "" {
			raw, msg = res.detail, "inside HOPS check: a site couldn't be reached"
		}
		slog.Warn(msg, "component", "status", "address", addr, "error", raw)
	}
	if res.frame.State == "" {
		// Every path of the probe sets an answer when asked; never "fine" by default.
		return frameUnknown(frameUnreadable)
	}
	return res.frame
}

// webAddress: an http(s) address with a host.
func webAddress(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}

// frameFailed is the answer for a probe that got no usable answer: the
// clause the tile's badge would show, in brackets after "HOPS couldn't
// reach it" (its own brackets become a comma).
func frameFailed(shown string) FrameVerdict {
	if shown == "" || shown == shownUnknown {
		return frameUnknown(frameNoCause)
	}
	if frameConnectWords[shown] {
		return frameUnknown(shown)
	}
	return frameUnknown("HOPS couldn't reach it (" + unbracket(shown) + ")")
}

// frameConnectWords are the badge's words for a connection that failed in a known way: plain, with no network term, so
// the check says them as they are (review R26-5: one wording per cause, on the badge and in the check alike); the raw
// cause is logged once (CheckFrame).
var frameConnectWords = map[string]bool{shownRefused: true, shownReset: true, shownUnreachable: true}

// frameErrorPage is the answer for a site that sent an error page (shown:
// the badge's words for its code).
func frameErrorPage(shown string) FrameVerdict {
	return frameUnknown("it sent an error page instead of its own (" + unbracket(shown) + "), so HOPS couldn't read its answer")
}

// unbracket turns the badge's "words (detail)" into "words, detail", for a
// clause that is itself in brackets.
func unbracket(s string) string {
	if i := strings.LastIndex(s, " ("); i > 0 && strings.HasSuffix(s, ")") {
		return s[:i] + ", " + s[i+2:len(s)-1]
	}
	return s
}

// origin is a scheme, host and port, lower case, with the scheme's default
// port filled in.
type origin struct{ scheme, host, port string }

func originOf(u *url.URL) (origin, bool) {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return origin{}, false
	}
	o := origin{scheme: strings.ToLower(u.Scheme), host: strings.ToLower(u.Hostname()), port: u.Port()}
	if o.port == "" {
		o.port = defaultPort(o.scheme)
	}
	return o, true
}

func defaultPort(scheme string) string {
	if scheme == "https" {
		return "443"
	}
	return "80"
}

// judgeFrame reads a final answer's headers: does the site let hops (the
// address the admin's browser uses for HOPS) show the page at site in a
// window? An enforced Content-Security-Policy with frame-ancestors wins over
// X-Frame-Options, as in a browser.
func judgeFrame(h http.Header, site *url.URL, hops string) FrameVerdict {
	hu, _ := url.Parse(hops) // nil after an error, which originOf refuses
	ho, ok := originOf(hu)
	so, sok := originOf(site)
	if !ok || !sok { // never so from a browser's page: api.hopsOrigin always has an address, and the site answered at its own
		return frameUnknown(frameUnreadable)
	}
	if v, found := judgeFrameAncestors(h.Values("Content-Security-Policy"), ho, so); found {
		return v
	}
	return judgeXFO(h.Values("X-Frame-Options"), ho, so)
}

// httpInHTTPS: the page at hops was opened over https, and one of the addresses the window would load (the tile's own,
// and the one a redirect ended at) is http: mixed content, which some browsers block, and the window then stays blank. Not for the
// browser's own computer (localhost, 127.x, ::1), which they all allow.
func httpInHTTPS(hops string, sites ...*url.URL) bool {
	if hu, err := url.Parse(hops); err != nil || !strings.EqualFold(hu.Scheme, "https") {
		return false
	}
	for _, u := range sites {
		if u.Scheme != "http" {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if a, ok := netguard.ParseIP(host); (ok && a.IsLoopback()) || host == "localhost" || strings.HasSuffix(host, ".localhost") {
			continue
		}
		return true
	}
	return false
}

// judgeXFO is the HTML standard's X-Frame-Options check for a page whose only
// ancestor is HOPS: conflicting values refuse, an unknown one is ignored.
func judgeXFO(values []string, hops, site origin) FrameVerdict {
	set := map[string]bool{}
	for _, v := range values {
		// An empty member is kept, as the HTML standard keeps it ("SAMEORIGIN, " is two values).
		for _, p := range strings.Split(v, ",") {
			set[strings.ToLower(strings.TrimSpace(p))] = true
		}
	}
	if len(set) > 1 {
		if set["deny"] || set["sameorigin"] || set["allowall"] {
			return FrameVerdict{State: FrameRefuses}
		}
		return FrameVerdict{State: FrameOpens}
	}
	switch {
	case set["deny"]:
		return FrameVerdict{State: FrameRefuses}
	case set["sameorigin"] && hops != site:
		return FrameVerdict{State: FrameRefuses}
	}
	return FrameVerdict{State: FrameOpens}
}

var (
	cspSchemeSource = regexp.MustCompile(`^[a-z][a-z0-9+.\-]*:$`)
	cspHostSource   = regexp.MustCompile(`^(?:([a-z][a-z0-9+.\-]*)://)?(\*|(?:\*\.)?[a-z0-9\-]+(?:\.[a-z0-9\-]+)*)(?::(\d+|\*))?(/[^\s]*)?$`)
)

// judgeFrameAncestors reads every enforced policy's frame-ancestors (found:
// at least one policy has it). Every policy must let HOPS in; a source it
// can't read, with none refusing, is "couldn't tell".
func judgeFrameAncestors(headers []string, hops, site origin) (FrameVerdict, bool) {
	found, unreadable := false, false
	for _, header := range headers {
		for _, policy := range strings.Split(header, ",") {
			for _, directive := range strings.Split(policy, ";") {
				tokens := strings.Fields(strings.ToLower(directive))
				if len(tokens) == 0 || tokens[0] != "frame-ancestors" {
					continue
				}
				found = true
				switch allowsAncestor(tokens[1:], hops, site) {
				case ancestorRefused:
					return FrameVerdict{State: FrameRefuses}, true
				case ancestorUnreadable:
					unreadable = true
				}
				break // only a policy's first frame-ancestors counts
			}
		}
	}
	if !found {
		return FrameVerdict{}, false
	}
	if unreadable {
		return frameUnknown(frameUnreadable), true
	}
	return FrameVerdict{State: FrameOpens}, true
}

type ancestorAnswer int

const (
	ancestorAllowed ancestorAnswer = iota
	ancestorRefused
	ancestorUnreadable
)

// allowsAncestor matches HOPS's origin against one frame-ancestors source
// list (CSP 3: 'none' alone, or an empty list, matches nothing; * any web
// page; 'self' the site's own origin; scheme and host sources; an http
// source also matches its https upgrade). A source it can't read makes the
// list unreadable unless another source already lets HOPS in.
func allowsAncestor(sources []string, hops, site origin) ancestorAnswer {
	if len(sources) == 0 || (len(sources) == 1 && sources[0] == "'none'") {
		return ancestorRefused
	}
	unreadable := false
	for _, s := range sources {
		switch {
		case s == "'none'":
			continue
		case s == "*":
			return ancestorAllowed
		case s == "'self'":
			if hops == site || (site.scheme == "http" && hops.scheme == "https" && hops.host == site.host &&
				(hops.port == site.port || (site.port == "80" && hops.port == "443"))) {
				return ancestorAllowed
			}
		case strings.HasPrefix(s, "'"):
			continue // a keyword frame-ancestors doesn't use ('unsafe-inline', a nonce…): browsers ignore it
		case cspSchemeSource.MatchString(s):
			if schemeMatches(strings.TrimSuffix(s, ":"), hops.scheme) {
				return ancestorAllowed
			}
		default:
			m := cspHostSource.FindStringSubmatch(s)
			if m == nil || (m[4] != "" && m[4] != "/") {
				// A path other than "/": CSP 3 compares it with HOPS's page's path, which
				// HOPS can't know here, so it can't tell (never "opens").
				unreadable = true
				continue
			}
			if hostSourceMatches(m[1], m[2], m[3], hops, site) {
				return ancestorAllowed
			}
		}
	}
	if unreadable {
		return ancestorUnreadable
	}
	return ancestorRefused
}

func schemeMatches(want, got string) bool {
	return want == got || (want == "http" && got == "https")
}

func hostSourceMatches(scheme, host, port string, hops, site origin) bool {
	if scheme == "" {
		scheme = site.scheme
	}
	if !schemeMatches(scheme, hops.scheme) {
		return false
	}
	switch {
	case host == "*":
	case strings.HasPrefix(host, "*."):
		if !strings.HasSuffix(hops.host, host[1:]) {
			return false
		}
	case host != hops.host:
		return false
	}
	switch port {
	case "*":
		return true
	case "":
		return hops.port == defaultPort(hops.scheme)
	}
	return port == hops.port || (port == "80" && hops.port == "443")
}
