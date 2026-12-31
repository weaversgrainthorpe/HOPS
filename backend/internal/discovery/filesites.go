package discovery

// Sites from a file (Task 142: only this file). A check covers the addresses
// in the file just given, and nothing else: HOPS keeps no list of addresses
// between checks, and never keeps the file. What one check found is kept with
// it in the latest-scan tables, like any scan: its rows, its counts and every
// address that didn't become a row, in a group with why. Every address is
// checked, on your home network or on the internet (owner 2026-12-12).
// Deleted with the check.

import (
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"net"
	"net/url"
	"strconv"
	"strings"
)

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
// (a file entry's group). Every address of the file is in exactly one group
// or is a row's own link: the check's tally adds them up (fileTally).
const (
	FileGroupSamePage   = "same-page"   // opens the same page as another address of the file, so they share one result
	FileGroupBehind     = "behind"      // the address a name of the file forwards to (the name's row says it)
	FileGroupLookup     = "lookup"      // a name HOPS couldn't open: no such name, no answer, no address, not looked up, or only addresses HOPS never opens
	FileGroupNoAnswer   = "no-answer"   // didn't answer
	FileGroupNotPage    = "not-page"    // answered, but not with a page a person can open
	FileGroupNotChecked = "not-checked" // not checked: the check stopped first, past the site limit, or a test build
	FileGroupNotRead    = "not-read"    // past a limit on what HOPS reads from one file (host name only)
)

// FileGroups is every group, in the order the results page shows them.
var FileGroups = []string{FileGroupSamePage, FileGroupBehind, FileGroupLookup, FileGroupNoAnswer, FileGroupNotPage, FileGroupNotChecked, FileGroupNotRead}

// Why an address's name wasn't judged (FileGroupLookup's reasons; phase 3.7c d2): "no such name" and "no answer"
// are different news, said differently, each with what to do.
const (
	// NameNotFoundText: the name server says there is no such name (pacedLookup's rule).
	NameNotFoundText = "No site has this name. If it's one of your sites, check it's spelt right in your file. If it's just a word in " +
		"your file, such as a setting, there's nothing to do."
	// LookupFailedText: HOPS asked for the name and got no answer (timed out, refused, a server failure).
	LookupFailedText = "HOPS asked for this name's address but got no answer. Check the network settings of the " +
		"computer HOPS runs on, then check your file again on Settings › Discovery › Sites from a file."
	NoAddressText = "Its name doesn't lead to any address, so there was nothing to open. If you still use it, check " +
		"it is spelt right in your file."
	// NotLookedUpText: the check ended (cancelled, or past Longest scan) before the name's turn.
	NotLookedUpText = "Its name wasn't looked up: the check stopped first. To check it, check your file again on " +
		"Settings › Discovery › Sites from a file."
	NameBlockedText = "Its name leads only to kinds of address HOPS never connects to, for safety. If it is one of " +
		"your own sites, give it an address on your home network."
	NotCheckedText = "Not checked: the check stopped first"
	// TestBuildOnlyText: a dev test build (--status-loopback-only) didn't
	// open the address, or where it sends visitors (filecheck_testbuild_dev.go).
	TestBuildOnlyText = "This test build of HOPS opens only addresses on this computer"
	// IntoHomeText: an internet site that sends visitors into your home
	// network (E3, owner 2026-12-12).
	IntoHomeText = "Sends visitors into your home network, which HOPS doesn't follow from an internet site"
	// ThisComputerText: an address that means the computer the file was written on (127.x, ::1, localhost,
	// host.docker.internal), never opened by a file check.
	ThisComputerText = "This address means the computer the file was written on, so a tile for it wouldn't open the " +
		"same thing for everyone. If it's a service on that computer, use that computer's network address in your file instead."
	// NameLeadsHereText: a name that leads only to HOPS's own computer (127.x, ::1), so HOPS doesn't open it.
	NameLeadsHereText = "Its name leads back to the computer HOPS runs on, so HOPS didn't open it. If it's a service on that " +
		"computer, use that computer's network address in your file instead."
	// TurnedOffText: a site the proxy's settings turn off (an Nginx Proxy Manager host with "enabled": false).
	TurnedOffText = "Turned off in your proxy settings, so HOPS didn't check it."
	// FileCopyText: the same address again in the file: listed with what happened to its first time.
	FileCopyText = "Your file has this address more than once. HOPS treated them as one."
)

// ThisComputerWords is why address (as FileAddressText writes it) wasn't checked, for scanfacts.FileThisComputer: written
// as the computer the file was written on, or a name that leads back to HOPS's own.
func ThisComputerWords(address string) string {
	if _, rest, ok := strings.Cut(address, "://"); ok {
		address = rest
	}
	if u, err := url.Parse("http://" + address); err == nil && u.Hostname() != "" && !thisComputerAddress(u.Hostname()) {
		return NameLeadsHereText
	}
	return ThisComputerText
}

// UnreadWords is why an address wasn't read, for scanfacts.FileFavouriteUnreadable: address is a favourite's title
// (favouriteName), an address as the file writes it (unreadAddress) or a range of addresses (rangeEnding).
func UnreadWords(address string) string {
	if address == unnamedFavourite || strings.HasPrefix(address, `"`) {
		return "HOPS couldn't read this favourite's address. If it is one of your sites, open it in your browser and check " +
			"its address there, then add its tile yourself while editing a dashboard."
	}
	if _, end, isRange := strings.Cut(address, "/"); isRange {
		return "The /" + end + " at its end makes this a range of addresses, not one site, so HOPS didn't check it. If it's one " +
			"of your sites, add its tile yourself while editing a dashboard."
	}
	return "HOPS couldn't read this address. If it's one of your sites, check it's written right in your file, or add its " +
		"tile yourself while editing a dashboard."
}

// LeftOutWords is why n addresses of the file, listed as one line, weren't read (UnnamedAddress).
func LeftOutWords(n int) string {
	beside := "it"
	if n > 1 {
		beside = "them"
	}
	return "HOPS left out " + counted.Words(n, "address", "addresses") + " here, because a user name or password may stand beside " +
		beside + ". If one of your sites is missing from the results, add its tile yourself while editing a dashboard."
}

// SamePageText is why an address shares a result with another address of the file: link is that result's address (or,
// for a copy of an address the file has twice, that address).
func SamePageText(link string) string {
	return "Opens the same page as " + link + ", so they share one result."
}

// AddressLimitText: an address past the most one file check checks (E4; counted in addresses since 2026-12-13). The counts line says what to do
// (store's fileCountsWords).
var AddressLimitText = "Not checked: past the first " + counted.Text(FileAddressLimit) + " addresses in your file, the most HOPS checks from one file"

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

// FileUploadNotes is what the upload that started a check read from its file.
type FileUploadNotes = scanfacts.FileFacts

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
