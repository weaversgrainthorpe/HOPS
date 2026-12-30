package store

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Discovery's words (owner, item 5: "Store the fact, word it when shown"; words.go's pattern): every kind is
// stored as a kind and its values, and worded here when shown, so a wording fix reaches the stored scan. The
// words are today's sentences, kind for kind; where discovery exports a sentence it is used from there. A kind
// this HOPS doesn't know (written by a newer release) is still worded, saying so, and never dropped (decision
// 12).

func unrecognised(what, kind string) string {
	return what + " for a reason this HOPS doesn't recognise (" + quoted(kind) + ")"
}

// scanFailureWords says why the scan failed; source is the scan's (a file check's own words where they differ),
// minutes is a time-limit's limit.
func scanFailureWords(kind, source string, minutes int) string {
	if source == scanfacts.SourceFile {
		return fileCheckFailureWords(kind, minutes)
	}
	switch kind {
	case "invalid-targets":
		return "HOPS couldn't start this scan: its addresses aren't ones HOPS can scan. Click New scan on Settings › " +
			"Discovery and type the addresses again"
	case "shutdown":
		return "The scan was stopped because HOPS shut down, so it didn't finish. To scan again, " + discovery.NewScanHow
	case "time-limit":
		return "The scan stopped after reaching its time limit of " + timeLimitWords(minutes) + ", so it is incomplete; " +
			"the results found so far are kept. To give scans more time: " + longestScanHow + "; then " + discovery.NewScanHow
	case "restarted":
		return discovery.RestartedScanReason
	case "stopped":
		return discovery.StuckScanReason
	case "not-started":
		return discovery.StartFailedText
	}
	return unrecognised("The scan failed", kind) + ". To scan again, " + discovery.NewScanHow
}

// longestScanHow is how to change Longest scan, the time limit of a scan and of a file check (R3.7c c5: the real
// place, as backupNumberHow says Number of backups kept's).
var longestScanHow = "Settings › Global settings › Discovery › " + SettingLabel(settings.KeyDiscoveryMaxScanMinutes) +
	", change it, and click Save"

// timeLimitWords is a scan's time limit in the one wording of a length of time ("30 minutes", "1 hour 30 minutes").
func timeLimitWords(minutes int) string {
	return hopstime.DurationWords(time.Duration(minutes) * time.Minute)
}

// fileCheckFailureWords says why a check of the addresses in a file failed: a check, never a scan, started again
// only by giving HOPS the file again (Sites from a file).
func fileCheckFailureWords(kind string, minutes int) string {
	const again = "Give HOPS the file again on Settings › Discovery › Sites from a file"
	switch kind {
	case "shutdown":
		return "The check of your file's addresses was stopped because HOPS shut down, so it didn't finish. " + again
	case "time-limit":
		return "The check of your file's addresses stopped after reaching its time limit of " + timeLimitWords(minutes) +
			", so it is incomplete; the sites found so far are kept, and the rest are under Not checked. To give checks " +
			"more time: " + longestScanHow + "; then " + strings.ToLower(again[:1]) + again[1:]
	case "restarted":
		return "HOPS restarted before the check of your file's addresses finished. " + again + "."
	case "stopped":
		return "HOPS stopped working on the check of your file's addresses before it finished, so it is marked as " +
			"failed. " + again + " if you need it checked."
	case "not-started":
		return discovery.StartFileFailedText
	}
	return unrecognised("The check of your file's addresses failed", kind) + ". " + again
}

// fetchFailureWords: why a page stopped loading (discovery's fetchFailure kinds).
func fetchFailureWords(kind string) string {
	switch kind {
	case "too-long":
		return "it took too long"
	case "closed":
		return "the server closed the connection"
	case "tls":
		return "the secure (https) connection failed"
	case "other":
		return "the server didn't answer properly"
	}
	return "for a reason this HOPS doesn't recognise (" + quoted(kind) + ")"
}

// statusWords: an answer whose status isn't a page to use.
func statusWords(code int) string {
	if t := http.StatusText(code); t != "" {
		return fmt.Sprintf("Answered, but not with a web page (%d %s)", code, t)
	}
	return fmt.Sprintf("Answered, but not with a web page (HTTP %d)", code)
}

// leftOutWords: why an address that answered isn't listed (leftout.go's sentences).
func leftOutWords(l LeftOut) string {
	switch l.Reason {
	case "not-http":
		return "The port is open, but it didn't answer as a web page"
	case "timeout":
		return "The port is open, but it didn't answer in time"
	case "tls":
		return "The port is open, but its secure (https) connection failed"
	case "data":
		return "Answered with data, not a web page"
	case "empty":
		return "Answered with an empty page"
	case "default-page":
		return "Answered with a web server's default page, not an app"
	case "unfinished":
		return "The page didn't finish loading: " + fetchFailureWords(l.FetchFailure)
	case "status":
		return statusWords(l.HTTPCode)
	case "redirect":
		return "Sends visitors to " + l.Target + ". HOPS doesn't open pages on another address."
	case "redirect-dead":
		return "Sends visitors to another page on this address, which didn't answer (" + fetchFailureWords(l.FetchFailure) + ")"
	case "redirect-odd":
		return "Sends visitors to another page, which HOPS doesn't open"
	case "two-hops":
		return "Keeps sending visitors to another page (more than once)"
	case "redirect-same-host":
		return fmt.Sprintf("Sends visitors to %s (port %d), which HOPS checks on its own.", l.Target, l.TargetPort)
	case "redirect-same-host-closed":
		return fmt.Sprintf("Sends visitors to %s (port %d), which this scan didn't find open.", l.Target, l.TargetPort)
	case "host-out-of-time":
		return "HOPS ran out of time checking this address, so it couldn't tell whether this is a web page."
	case "unjudged":
		return "HOPS couldn't finish checking this port, so it couldn't tell whether this is a web page."
	}
	return unrecognised("HOPS left this address out", l.Reason)
}

// gatewayProblemWords: why the gateway wasn't found or wasn't checked.
func gatewayProblemWords(problem, address string) string {
	switch problem {
	case scanfacts.GatewayNoRoute:
		return "This computer has no IPv4 default route, so HOPS found no gateway to check (HOPS only checks an IPv4 gateway)."
	case scanfacts.GatewayUnreadable:
		return "HOPS couldn't read this computer's network routes. " + plainerr.LogsHaveReason + "."
	case scanfacts.GatewayUnsupported:
		return "HOPS can't look up the gateway on this kind of computer."
	case scanfacts.GatewayTestBuildOff:
		return "The gateway check is switched off in this test build of HOPS."
	case scanfacts.GatewayNeverScans:
		return "Its address, " + address + ", is one HOPS never scans (link-local, multicast, reserved or unspecified)."
	case scanfacts.GatewayNotHome:
		return "This computer's gateway (" + address + ") isn't on your home network, so HOPS didn't check it."
	case scanfacts.GatewayLoopback:
		return "This scan only covers this computer, so the router wasn't checked."
	case scanfacts.GatewayListenOnly:
		return "A Listen only scan tries no web ports, so HOPS didn't check the router for a web page."
	}
	return unrecognised("HOPS didn't check this computer's gateway", problem) + "."
}

// GatewayMissingWords says why a network scan has no gateway record, by its state (Task 161, M4): every scan
// saves one as it starts, so a finished scan without one is a save that failed. Never blamed on an older version:
// every scan in the tables is this HOPS's own.
func GatewayMissingWords(state string) string {
	switch state {
	case discovery.StatePending, discovery.StateRunning:
		return "This scan hasn't checked this computer's gateway yet. Reload the page in a moment."
	case discovery.StateFailed, discovery.StateCancelled:
		return "This scan stopped before HOPS saved what it found on this computer's gateway."
	}
	return "HOPS couldn't save what it found on this computer's gateway for this scan. Run the scan again; " +
		plainerr.IfItKeepsHappening + "."
}

// noAnswerWords: why an address gave no answer, in discovery's words (NoAnswerWords, the one place they are
// written, shared with Look up).
func noAnswerWords(cause string) string {
	if w, ok := discovery.NoAnswerWords(cause); ok {
		return w
	}
	return "no answer, for a reason this HOPS doesn't recognise (" + quoted(cause) + ")"
}

// domainWhyWords: why a name on Your domain gave no answer.
func domainWhyWords(why string) string {
	switch why {
	case scanfacts.DomainWhyNoAddress:
		return "your DNS server has no address for the name"
	case scanfacts.DomainWhyNotFound:
		return "your DNS server says the name doesn't exist"
	case scanfacts.DomainWhyTimeout:
		return "your DNS server didn't answer in time, so HOPS couldn't look the name up"
	case scanfacts.DomainWhyError:
		return "HOPS couldn't look the name up: your DNS server answered with an error"
	}
	return noAnswerWords(why)
}

// domainName is the name a domain check tried: its link's host.
func domainName(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Hostname() == "" {
		return link
	}
	return u.Hostname()
}

// domainWords: what trying the row's link on Your domain found, and which link the row uses (today the
// browser's domainLine); current is the row's link now.
func domainWords(dc DomainCheck, current string) string {
	n := dc.Name
	switch dc.Outcome {
	case "same":
		if current == dc.AddressURL {
			return n + ": same app; using the address (your choice)"
		}
		return n + ": same app, using it"
	case "no-answer":
		if dc.Why != "" {
			return n + ": no answer (" + domainWhyWords(dc.Why) + "), using the address"
		}
		return n + ": no answer, using the address"
	case "different":
		app := orNone(dc.App)
		if dc.App == "" && dc.ErrorCode != 0 {
			app = "an error page, code " + strconv.Itoa(dc.ErrorCode)
		}
		return n + ": a different app (" + app + "), using the address"
	case "redirect":
		t := dc.Target
		if t == "" {
			t = "another page"
		}
		return n + ": sends visitors to " + t + ", which HOPS doesn't follow, using the address"
	case "outside":
		return n + ": not on your home network, using the address"
	case "out-of-time":
		return n + ": not checked (time ran out), using the address"
	case "stopped":
		return n + ": not checked (the scan was stopped), using the address"
	case "shared":
		return n + ": another machine has the same name, so HOPS can't tell which it is; using the address"
	case "shared-after-added":
		return n + ": another machine turned out to have the same name after this result was added as a tile; check that tile's link"
	case "used-by-port":
		return n + ": already the link of port " + strconv.Itoa(dc.Port) + " on this machine, using the address"
	case "not-tried":
		return "not tried: HOPS can't tell which app this is, so it can't check " + n
	}
	return n + ": " + unrecognised("HOPS can't say what happened", dc.Outcome) + ", using the address"
}

// fileEntryWords: why an address of a file isn't a row, with the note that its name gave no site.
func fileEntryWords(e FileEntry) string {
	var w string
	switch e.Reason {
	case "":
		switch e.Group {
		case discovery.FileGroupBehind:
			w = e.Name
		case discovery.FileGroupNoAnswer:
			w = noAnswerWords(e.NoAnswer)
		}
	case scanfacts.FileNotReadTooMany:
		w = discovery.NotReadTooMany
	case scanfacts.FileNotReadNmapCap:
		w = discovery.NotReadNmapCap
	case scanfacts.FileNameNotFound:
		w = discovery.NameNotFoundText
	case scanfacts.FileLookupFailed:
		w = discovery.LookupFailedText
	case scanfacts.FileNoAddress:
		w = discovery.NoAddressText
	case scanfacts.FileNotLookedUp:
		w = discovery.NotLookedUpText
	case scanfacts.FileNameBlocked:
		w = discovery.NameBlockedText
	case scanfacts.FileNotChecked:
		w = discovery.NotCheckedText
	case scanfacts.FileAddressLimit:
		w = discovery.AddressLimitText
	case scanfacts.FileTestBuildOnly:
		w = discovery.TestBuildOnlyText
	case scanfacts.FileThisComputer:
		w = discovery.ThisComputerWords(e.Address)
	case scanfacts.FileTurnedOff:
		w = discovery.TurnedOffText
	case scanfacts.FileCopy:
		w = discovery.FileCopyText
		if e.Group == discovery.FileGroupBehind && e.Name != "" {
			// Behind your proxy's column is the name its row uses: the copy says that name, as its first time does.
			w = e.Name + " (" + w + ")"
		}
	case scanfacts.FileIntoHome:
		w = discovery.IntoHomeText
	case scanfacts.FileSamePage:
		w = discovery.SamePageText(e.Link)
	case scanfacts.FileOutside:
		w = discovery.OutsideHomeText
	case scanfacts.FileRedirectNoAnswer:
		w = "Sends visitors to " + e.Target + ", which didn't answer (" + noAnswerWords(e.NoAnswer) + ")"
	case scanfacts.FileRedirectNotLookedUp:
		w = "Sends visitors to " + e.Target + ", which couldn't be looked up"
	case scanfacts.FileOtherAddress:
		w = "Sends visitors to " + e.Target + ". HOPS follows a redirect only when it stays on the same name, so it didn't open that one."
	case scanfacts.FileFavouriteScript:
		w = "A favourite that runs a script, not a website, so there's nothing to make a tile of."
	case scanfacts.FileFavouriteList:
		w = "A favourite that is one of your browser's own lists (such as Most visited), not a website, so there's nothing to make a tile of."
	case scanfacts.FileFavouriteBrowser:
		w = "A favourite that opens one of your browser's own pages, not a website, so there's nothing to make a tile of."
	case scanfacts.FileFavouriteFile:
		w = "A favourite that opens a file, not a website, so there's nothing to make a tile of."
	case scanfacts.FileFavouriteOther:
		w = "A favourite that isn't a website (its address starts with " + quoted(e.Target) + "), so HOPS didn't check it. " +
			"To have a tile for it, add one yourself while editing a dashboard."
	case scanfacts.FileFavouriteEmpty:
		w = "A favourite with no web address in it, so there's nothing to make a tile of."
	case scanfacts.FileFavouriteUnreadable:
		w = "HOPS couldn't read this favourite's address. If it is one of your sites, open it in your browser and check " +
			"its address there, then add its tile yourself while editing a dashboard."
	case scanfacts.FileNotFound404:
		w = "Its page wasn't found (404)"
	case scanfacts.FileGone410:
		w = "Its page is gone (410)"
	case scanfacts.LeftOutTwoHops, scanfacts.LeftOutNotHTTP, scanfacts.LeftOutData, scanfacts.LeftOutEmpty,
		scanfacts.LeftOutDefaultPage, scanfacts.LeftOutUnfinished, scanfacts.LeftOutStatus, scanfacts.LeftOutRedirect,
		scanfacts.LeftOutRedirectOdd:
		w = leftOutWords(LeftOut{Reason: e.Reason, HTTPCode: e.HTTPCode, Target: e.Target, FetchFailure: e.FetchFailure})
	default:
		w = unrecognised("HOPS didn't make a row of this address", e.Reason)
	}
	if e.NoSiteName != "" {
		note := "its name " + e.NoSiteName + " gave no site, so HOPS checked this address instead"
		if w == "" {
			return note
		}
		return w + " (" + note + ")"
	}
	return w
}

// fileGroupWords is how the counts line says each group's addresses, in the results page's order: what they did,
// agreeing with 1 or more.
var fileGroupWords = []struct{ group, one, many string }{
	{discovery.FileGroupSamePage, "opened the same page as another address", "opened the same page as another address"},
	{discovery.FileGroupBehind, "is behind your proxy", "are behind your proxy"},
	{discovery.FileGroupLookup, "had a name HOPS couldn't open", "had a name HOPS couldn't open"},
	{discovery.FileGroupNoAnswer, "didn't answer", "didn't answer"},
	{discovery.FileGroupNotPage, "answered without a page", "answered without a page"},
	{discovery.FileGroupNotChecked, "wasn't checked", "weren't checked"},
	{discovery.FileGroupNotRead, "wasn't read", "weren't read"},
}

// fileCountsWords is a file check's counts line: of found addresses, rows became results (the file's own
// addresses, not a path word's finds) and the rest went to the groups in counts; limited of them were past the
// most addresses HOPS checks from one file (FileAddressLimit). Only the groups that aren't 0 are named (owner feedback
// 2026-12-12); a group absent from counts (every group counted from the saved addresses when they couldn't all be
// saved) is "an unknown number", never 0 and never left out (R2). When no
// address became a result, the line leads with that and why, and says what the admin can do. Every count is in the
// one number style and agrees with its verb (counted, R30).
func fileCountsWords(found, rows int, counts map[string]int, limited int) string {
	var parts []string
	shown := 0
	for _, g := range fileGroupWords {
		n, known := counts[g.group]
		switch {
		case !known:
			parts = append(parts, "an unknown number "+g.many)
		case n > 0:
			parts = append(parts, counted.Words(n, g.one, g.many))
		default:
			continue
		}
		shown++
	}
	var w string
	switch {
	case found == 0:
		w = "HOPS found no addresses in your file."
	case rows == 0:
		w = "None of the " + counted.Words(found, "address", "addresses") + " in your file became a result"
		if found == 1 && shown == 1 {
			w = "The address in your file didn't become a result"
			if g := soleGroup(counts); g >= 0 && counts[fileGroupWords[g].group] == 1 {
				parts = []string{"it " + fileGroupWords[g].one}
			}
		}
		if len(parts) > 0 {
			w += ": " + joinAnd(parts)
		}
		w += "."
		if shown == 1 {
			w += " Open the group below to see why."
		} else if shown > 1 {
			w += " Open each group below to see why."
		}
		if counts[discovery.FileGroupNoAnswer] > 0 {
			w += " If a site should answer, check it is running and that its address in your file is right."
		}
	case shown == 0 && rows == found:
		if found == 1 {
			w = "Your file had 1 address, and it became a result."
		} else {
			w = "Your file had " + counted.Words(found, "address", "addresses") + ", and each one became a result."
		}
	default:
		w = "Your file had " + counted.Words(found, "address", "addresses") + ": " +
			joinAnd(append([]string{counted.Words(rows, "became a result", "became results")}, parts...)) + "."
	}
	return w + addressLimitWords(counts, limited)
}

// addressLimitWords is the counts line's sentence for the addresses past the most HOPS checks from one file, and
// how to check them; "" for none. Their number is said only when the Not checked group's count is known.
func addressLimitWords(counts map[string]int, limited int) string {
	if limited == 0 {
		return ""
	}
	lead := " HOPS checks at most " + counted.Text(discovery.FileAddressLimit) + " addresses from one file, so "
	const where = " and check it on Settings › Discovery › Sites from a file."
	if _, known := counts[discovery.FileGroupNotChecked]; !known {
		return lead + "the rest weren't checked: to check them, put them in a file of their own" + where
	}
	if limited == 1 {
		return lead + "1 of them wasn't checked: to check it, put it in a file of its own" + where
	}
	return lead + counted.Text(limited) + " of them weren't checked: to check them, put them in a file of their own" + where
}

// soleGroup is the index in fileGroupWords of the one group counts names (known and not 0), or -1.
func soleGroup(counts map[string]int) int {
	at := -1
	for i, g := range fileGroupWords {
		if n, known := counts[g.group]; known && n > 0 {
			if at >= 0 {
				return -1
			}
			at = i
		}
	}
	return at
}

// joinAnd is parts as a list: "a", "a and b", "a, b and c".
func joinAnd(parts []string) string {
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// WarningsLostWords: a warning of this scan couldn't be saved, so some may be missing (warnings_lost).
const WarningsLostWords = "HOPS couldn't save all of this scan's warnings, so some may be missing below. " + plainerr.LogsHaveReason + "."

// warningContext is what some warnings' words need beyond their own values: the scan's noun.
type warningContext struct {
	noun string // "scan", or "check" for a file check
}

func reasonIn(detail string) string { return inBrackets(detail) }

// warningKinds is every scan warning kind HOPS's code names (decision 12: no CHECK list), each with its
// words: today's sentences, kind for kind.
var warningKinds = map[string]func(w Warning, c warningContext) string{
	scanfacts.WarnNamesMissing: func(w Warning, _ warningContext) string {
		return "Some device names may be missing: " + counted.Text(w.Count) + " of " + counted.Words(w.Total, "address", "addresses") +
			" couldn't be looked up."
	},
	scanfacts.WarnDNSSettingsUnreadable: func(w Warning, _ warningContext) string {
		return "Names on your local domain may be missing: HOPS couldn't read this computer's name server settings" + reasonIn(w.Detail) + "."
	},
	scanfacts.WarnZonePartial: func(w Warning, _ warningContext) string {
		return "Names on " + w.Subject + " may be missing: its name server stopped partway through the list, so only some arrived."
	},
	scanfacts.WarnZoneRefused: func(w Warning, _ warningContext) string {
		return "Names on " + w.Subject + " may be missing: its name server wouldn't list them" + reasonIn(w.Detail) + "."
	},
	scanfacts.WarnMDNSFailed: func(w Warning, _ warningContext) string {
		return "Devices that announce themselves (Apple TV, AirPlay, printers) may be missing: HOPS couldn't listen for them here" + reasonIn(w.Detail) + "."
	},
	scanfacts.WarnMDNSPartial: func(w Warning, _ warningContext) string {
		return "Some devices that announce themselves (Apple TV, AirPlay, printers) may be missing: HOPS couldn't send " +
			counted.Text(w.Count) + " of its " + counted.Words(w.Total, "question", "questions") + " for them" + reasonIn(w.Detail) + "."
	},
	scanfacts.WarnSSDPCapped: func(w Warning, _ warningContext) string {
		return "Some smart TVs and media players may be missing: more than " + counted.Text(w.Count) + " devices answered, and HOPS asks only the first " + counted.Text(w.Count) + " what they are."
	},
	scanfacts.WarnSSDPFailed: func(w Warning, _ warningContext) string {
		return "Smart TVs and media players may be missing: HOPS couldn't ask for them here" + reasonIn(w.Detail) + "."
	},
	scanfacts.WarnSSDPPartial: func(w Warning, _ warningContext) string {
		return "Some smart TVs and media players may be missing: HOPS couldn't send " +
			counted.Text(w.Count) + " of its " + counted.Words(w.Total, "question", "questions") + " for them" + reasonIn(w.Detail) + "."
	},
	scanfacts.WarnSSDPUnread: func(w Warning, _ warningContext) string {
		said := counted.Text(w.Count) + " of them didn't say what they are"
		switch {
		case w.Total == 1:
			said = "it didn't say what it is"
		case w.Count == 1:
			said = "1 of them didn't say what it is"
		}
		return "Some smart TVs and media players may be missing: " + counted.Words(w.Total, "device", "devices") + " answered, but " + said +
			" in a way HOPS can read. If one you want isn't in the results, add its tile yourself while editing a dashboard."
	},
	scanfacts.WarnSNMPPartial: func(w Warning, _ warningContext) string {
		return "Printers, switches and UPSes may be missing: HOPS couldn't ask all of them" + reasonIn(w.Detail) + "."
	},
	scanfacts.WarnSNMPNotAsked: func(w Warning, _ warningContext) string {
		return "Printers, switches and UPSes may be missing: HOPS ran out of time before it had asked " + counted.Text(w.Count) + " of the " +
			counted.Words(w.Total, "address", "addresses") + ". To ask them all, " + discovery.NewScanHow + " and scan a smaller range."
	},
	scanfacts.WarnDetectorsUnreadable: func(w Warning, _ warningContext) string {
		// Shown for a scan and for the tile dialog's Look up alike, so it names neither (R29).
		return "HOPS couldn't read your detectors" + reasonIn(w.Detail) + ", so it used all its built-in detectors, including any you switched off. " + plainerr.TryAgain
	},
	scanfacts.WarnDetectorNothingToMatch: func(w Warning, _ warningContext) string {
		return "Your detector " + quoted(w.Subject) + " has nothing to match any more (site icons are no longer used), so it was skipped. On Settings › Discovery › Detectors, click Edit… on " + quoted(w.Subject) + " and add another thing to match, or click Delete for " + quoted(w.Subject) + " to remove it."
	},
	scanfacts.WarnDetectorBadPattern: func(w Warning, _ warningContext) string {
		return "Your detector " + quoted(w.Subject) + " was skipped: one of its patterns can't be used. On Settings › Discovery › Detectors, click Edit… on " + quoted(w.Subject) + " and fix the pattern."
	},
	scanfacts.WarnDomainUnusable: func(Warning, warningContext) string {
		return "HOPS didn't try links on your domain: this scan's domain isn't one HOPS can use. Click New scan on Settings › Discovery and type it again in Your domain. " + plainerr.LogsHaveReason + "."
	},
	scanfacts.WarnNameLinkNotReverted: func(w Warning, _ warningContext) string {
		return discovery.NameLinkNotReverted(w.Count)
	},
	scanfacts.WarnNameLinkAdded: func(w Warning, _ warningContext) string {
		return discovery.NameLinkAdded(w.Count)
	},
	scanfacts.WarnTileNotMarked: func(w Warning, _ warningContext) string {
		return "HOPS couldn't mark the tile " + quoted(w.Subject) + " as having a name another machine also has. Open that tile on your dashboard and check its link. " + plainerr.LogsHaveReason + "."
	},
	scanfacts.WarnLeftOutNotSaved: func(Warning, warningContext) string {
		return "HOPS couldn't save some of the addresses it left out (they answered, but not with a web page), so Settings › Discovery › Diagnostics may not show them all. " + plainerr.LogsHaveReason + "."
	},
	scanfacts.WarnResultNotSaved: func(Warning, warningContext) string {
		return "HOPS couldn't save some of the sites it found. " + plainerr.LogsHaveReason + "."
	},
	scanfacts.WarnGatewayNotSaved: func(Warning, warningContext) string {
		return "HOPS couldn't save what it found on this computer's gateway, so Settings › Discovery › Diagnostics may not say it. " + plainerr.LogsHaveReason + "."
	},
	scanfacts.WarnSlowHostNotSaved: func(Warning, warningContext) string {
		return "HOPS ran out of time on some addresses, or some ports stopped answering, but it couldn't save which, so Settings › Discovery › Diagnostics doesn't show them. " + plainerr.LogsHaveReason + "."
	},
	scanfacts.WarnProgressNotSaved: func(_ Warning, c warningContext) string {
		return "HOPS couldn't save this " + c.noun + "'s progress while it ran, so the list and the progress bar may not have shown it moving. Its results are here as it found them. " + plainerr.LogsHaveReason + "."
	},
	scanfacts.WarnFileEntriesNotSaved: func(Warning, warningContext) string {
		return "HOPS couldn't save some of what this check found, so the lists below may be missing addresses, and the counts " +
			"that come from those lists aren't known. Check the file again on Settings › Discovery › Sites from a file to see " +
			"them all. " + plainerr.LogsHaveReason + "."
	},
	scanfacts.WarnFileCountLost: func(w Warning, _ warningContext) string {
		return "HOPS lost count of " + counted.Words(w.Count, "address", "addresses") + " from your file, so the groups below don't add up. " + plainerr.LogsHaveReason + "."
	},
}

// WarningWords is w's words, as shown wherever a scan's warning is shown (also outside Discovery: the tile
// dialog's Look up says the detectors it couldn't use).
func WarningWords(w Warning) string {
	words, _ := warningWords(w)
	return words
}

// warningWordsIn is w's words, and whether its kind is one HOPS names.
func warningWordsIn(w Warning, c warningContext) (string, bool) {
	if c.noun == "" {
		c.noun = "scan"
	}
	if f, ok := warningKinds[w.Kind]; ok {
		return f(w, c), true
	}
	return "This is a warning this HOPS doesn't recognise (its kind is " + quoted(w.Kind) + "); it may come from a newer " +
		"release of HOPS, which can say what it means. Nothing to do", false
}

func warningWords(w Warning) (string, bool) { return warningWordsIn(w, warningContext{}) }
