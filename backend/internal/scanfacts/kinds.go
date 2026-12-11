package scanfacts

// Kinds the engine writes and the store's lists hold (store/discovery_lists.go uses these, never a copy).

// Where a scan's addresses came from (NewScan.Source).
const (
	SourceNetwork = "network"
	SourceFile    = "file"
)

// Why a scan failed (ScanEnd.Failure; store.ScanFailures), each worded when shown (store's scanFailureWords).
const (
	FailInvalidTargets = "invalid-targets" // its addresses aren't ones HOPS can scan
	FailShutdown       = "shutdown"        // HOPS shut down while it ran
	FailTimeLimit      = "time-limit"      // it reached Settings › Discovery's time limit (ScanEnd.TimeLimitMinutes)
	FailRestarted      = "restarted"       // HOPS restarted while it ran
	FailStopped        = "stopped"         // HOPS stopped working on it (no worker left)
	FailNotStarted     = "not-started"     // HOPS couldn't start it, so it never ran (its cause is in HOPS's log)
)

// Warning kinds (Warning.Kind): what a scan warns of, and which of Warning's values each uses. Each is worded
// when shown (store's warningKinds); a kind added here needs its words there (the store's tests check that).
const (
	WarnNamesMissing           = "names-missing"             // names couldn't be looked up: Count of Total addresses
	WarnDNSSettingsUnreadable  = "dns-settings-unreadable"   // this computer's name server settings couldn't be read (Detail)
	WarnZonePartial            = "zone-partial"              // the name server of zone Subject stopped partway through its list
	WarnZoneRefused            = "zone-refused"              // the name server of zone Subject wouldn't list its names (Detail)
	WarnMDNSFailed             = "mdns-failed"               // HOPS couldn't listen for devices that announce themselves (Detail)
	WarnMDNSPartial            = "mdns-partial"              // Count of Total questions for them couldn't be sent (Detail)
	WarnSSDPCapped             = "ssdp-capped"               // more media devices answered than HOPS asks (Count, the most it asks)
	WarnSSDPFailed             = "ssdp-failed"               // HOPS couldn't ask for smart TVs and media players (Detail)
	WarnSNMPPartial            = "snmp-partial"              // HOPS couldn't ask every printer, switch and UPS (Detail)
	WarnARPUnavailable         = "arp-unavailable"           // this system doesn't show which devices this computer talked to
	WarnARPFailed              = "arp-failed"                // HOPS couldn't read which devices this computer talked to (Detail)
	WarnDetectorsUnreadable    = "detectors-unreadable"      // your detectors couldn't be read (Detail)
	WarnDetectorNothingToMatch = "detector-nothing-to-match" // your detector Subject has nothing left to match
	WarnDetectorBadPattern     = "detector-bad-pattern"      // your detector Subject has a pattern HOPS can't use
	WarnDomainUnusable         = "domain-unusable"           // the scan's Your domain isn't one HOPS can use
	WarnScanUnreadable         = "scan-unreadable"           // the scan couldn't be read when it was about to start
	WarnTargetsUnusable        = "targets-unusable"          // the scan's addresses aren't ones HOPS can scan (Detail)
	WarnNameLinkNotReverted    = "name-link-not-reverted"    // Count rows with a shared name couldn't go back to their address
	WarnNameLinkAdded          = "name-link-added"           // Count rows of a tile's shared name were added
	WarnTileNotMarked          = "tile-not-marked"           // the tile Subject couldn't be marked as having a shared name
	WarnLeftOutNotSaved        = "left-out-not-saved"        // an address left out couldn't be saved
	WarnResultNotSaved         = "result-not-saved"          // a result couldn't be saved
	WarnGatewayNotSaved        = "gateway-not-saved"         // what the gateway check found couldn't be saved
	WarnSlowHostNotSaved       = "slow-host-not-saved"       // a slow machine couldn't be saved
	WarnProgressNotSaved       = "progress-not-saved"        // the scan's progress couldn't be saved
	WarnFileNoPlan             = "file-no-plan"              // HOPS no longer had the file's addresses
	WarnFileEntriesNotSaved    = "file-entries-not-saved"    // some of the file's addresses couldn't be saved
	WarnFileCounts             = "file-counts"               // the file check's counts (worked out from what it holds when shown)
	WarnFileCountLost          = "file-count-lost"           // HOPS lost count of Count of the file's addresses
	WarnFileCountsNotKept      = "file-counts-not-kept"      // the file check's counts couldn't be saved
	WarnUploadNotesNotKept     = "upload-notes-not-kept"     // what the upload read couldn't be saved
)

// WarningKinds is every warning kind, in the order above.
var WarningKinds = []string{WarnNamesMissing, WarnDNSSettingsUnreadable, WarnZonePartial, WarnZoneRefused, WarnMDNSFailed, WarnMDNSPartial, WarnSSDPCapped, WarnSSDPFailed, WarnSNMPPartial, WarnARPUnavailable, WarnARPFailed, WarnDetectorsUnreadable, WarnDetectorNothingToMatch, WarnDetectorBadPattern, WarnDomainUnusable, WarnScanUnreadable, WarnTargetsUnusable, WarnNameLinkNotReverted, WarnNameLinkAdded, WarnTileNotMarked, WarnLeftOutNotSaved, WarnResultNotSaved, WarnGatewayNotSaved, WarnSlowHostNotSaved, WarnProgressNotSaved, WarnFileNoPlan, WarnFileEntriesNotSaved, WarnFileCounts, WarnFileCountLost, WarnFileCountsNotKept, WarnUploadNotesNotKept}

// Why an address that answered isn't listed (LeftOut.Reason; store.LeftOutReasons), and the values each uses.
const (
	LeftOutNotHTTP                = "not-http"                  // open, but it didn't answer as a web page
	LeftOutTimeout                = "timeout"                   // open, but it didn't answer in time
	LeftOutTLS                    = "tls"                       // open, but its secure (https) connection failed
	LeftOutData                   = "data"                      // answered with data, not a web page
	LeftOutEmpty                  = "empty"                     // answered with an empty page
	LeftOutDefaultPage            = "default-page"              // a web server's default page
	LeftOutUnfinished             = "unfinished"                // the page stopped loading (FetchFailure)
	LeftOutStatus                 = "status"                    // a status that isn't a page (HTTPCode)
	LeftOutRedirect               = "redirect"                  // sends visitors to another address (Target, host and port)
	LeftOutRedirectDead           = "redirect-dead"             // sends visitors to a page here that didn't answer (FetchFailure)
	LeftOutRedirectOdd            = "redirect-odd"              // sends visitors to a page HOPS doesn't open
	LeftOutTwoHops                = "two-hops"                  // keeps sending visitors on, more than once
	LeftOutRedirectSameHost       = "redirect-same-host"        // to this machine's other port, checked on its own (Target, TargetPort)
	LeftOutRedirectSameHostClosed = "redirect-same-host-closed" // to this machine's port the scan didn't find open (Target, TargetPort)
	LeftOutHostOutOfTime          = "host-out-of-time"          // the machine's time ran out before HOPS could tell
	LeftOutUnjudged               = "unjudged"                  // HOPS couldn't finish checking the port
)

// LeftOutReasons is every left-out reason, in the order above.
var LeftOutReasons = []string{LeftOutNotHTTP, LeftOutTimeout, LeftOutTLS, LeftOutData, LeftOutEmpty, LeftOutDefaultPage,
	LeftOutUnfinished, LeftOutStatus, LeftOutRedirect, LeftOutRedirectDead, LeftOutRedirectOdd, LeftOutTwoHops,
	LeftOutRedirectSameHost, LeftOutRedirectSameHostClosed, LeftOutHostOutOfTime, LeftOutUnjudged}

// Why a page stopped loading, or a redirect's page didn't answer (FetchFailure; store.FetchFailures).
const (
	FetchTooLong = "too-long" // it took too long
	FetchClosed  = "closed"   // the server closed the connection
	FetchTLS     = "tls"      // the secure (https) connection failed
	FetchOther   = "other"    // the server didn't answer properly
)

// FetchFailures is every fetch failure, in the order above.
var FetchFailures = []string{FetchTooLong, FetchClosed, FetchTLS, FetchOther}

// Why the gateway wasn't found or wasn't checked (Gateway.Problem; store.GatewayProblems).
const (
	GatewayNoRoute      = "no-route"       // this computer has no IPv4 default route
	GatewayUnreadable   = "unreadable"     // its network routes couldn't be read
	GatewayUnsupported  = "unsupported"    // no gateway lookup on this kind of computer
	GatewayTestBuildOff = "test-build-off" // a dev test build never contacts the real router
	GatewayNeverScans   = "never-scans"    // its address is one HOPS never scans (Address)
	GatewayNotHome      = "not-home"       // its address isn't on the home network (Address)
	GatewayLoopback     = "loopback"       // the scan only covers this computer
	GatewayListenOnly   = "listen-only"    // a Listen only scan sends nothing
)

// GatewayProblems is every gateway problem, in the order above.
var GatewayProblems = []string{GatewayNoRoute, GatewayUnreadable, GatewayUnsupported, GatewayTestBuildOff,
	GatewayNeverScans, GatewayNotHome, GatewayLoopback, GatewayListenOnly}

// What a slow machine's time ran out before (SlowHost.Stopped; store.SlowHostStops). "": it didn't run out
// of time; only ports stopped answering.
const (
	SlowStoppedChecks = "checks" // its app checks
	SlowStoppedPorts  = "ports"  // trying every port
)

// SlowHostStops is every slow-machine stop, in the order above.
var SlowHostStops = []string{SlowStoppedChecks, SlowStoppedPorts}

// Why an address gave no answer (DomainCheck.Why; a file check's no-answer entries; store.NoAnswerCauses), each
// worded when shown (store's noAnswerWords).
const (
	NoAnswerBadPort        = "bad-port"         // HOPS doesn't open that port: it isn't for web pages
	NoAnswerTimeout        = "timeout"          // no answer within the lookup's time
	NoAnswerNameNotFound   = "name-not-found"   // no address was found for its name
	NoAnswerBlocked        = "blocked"          // HOPS does not connect to that kind of address
	NoAnswerRefused        = "refused"          // nothing is listening there
	NoAnswerUnreachable    = "unreachable"      // it can't be reached
	NoAnswerClosed         = "closed"           // the server cut the connection off
	NoAnswerClosedNoAnswer = "closed-no-answer" // the server closed the connection without an answer
	NoAnswerPlainHTTP      = "plain-http"       // it answers plain http://, not https://
	NoAnswerTLS            = "tls"              // the secure (https) connection could not be set up
	NoAnswerOther          = "other"            // the server did not answer properly
	NoAnswerNameOutside    = "name-outside"     // its name now leads outside the home network
)

// NoAnswerCauses is every no-answer cause, in the order above.
var NoAnswerCauses = []string{NoAnswerBadPort, NoAnswerTimeout, NoAnswerNameNotFound, NoAnswerBlocked, NoAnswerRefused,
	NoAnswerUnreachable, NoAnswerClosed, NoAnswerClosedNoAnswer, NoAnswerPlainHTTP, NoAnswerTLS, NoAnswerOther,
	NoAnswerNameOutside}

// Why a name on Your domain couldn't be looked up (DomainCheck.Why, beside the no-answer causes; store.DomainWhys).
const (
	DomainWhyNoAddress = "dns-no-address" // your DNS server has no address for the name
	DomainWhyNotFound  = "dns-not-found"  // your DNS server says the name doesn't exist
	DomainWhyTimeout   = "dns-timeout"    // your DNS server didn't answer in time
	DomainWhyError     = "dns-error"      // your DNS server answered with an error
)

// DomainWhys is every reason a name on Your domain gave no answer: the no-answer causes, then the lookup's.
var DomainWhys = append(append([]string(nil), NoAnswerCauses...), DomainWhyNoAddress, DomainWhyNotFound,
	DomainWhyTimeout, DomainWhyError)

// Why an address of a file check isn't a row (FileEntry.Reason; store.FileEntryReasons), beside the left-out
// reasons a page that answered without a page gives (WebPageProblem's, and LeftOutTwoHops). Each is worded when
// shown (store's fileEntryWords). The behind, public and no-answer groups have no reason: a behind entry names
// the name that forwards to it (Name), a no-answer entry its cause (NoAnswer).
const (
	FileNotReadTooMany      = "too-many"               // past the most addresses HOPS reads from one file
	FileNotReadNmapCap      = "nmap-cap"               // past the most web ports HOPS reads for one machine in an nmap file
	FileLookupFailed        = "lookup-failed"          // its name couldn't be looked up
	FileNoAddress           = "no-address"             // its name doesn't lead to any address
	FileNotLookedUp         = "not-looked-up"          // its name wasn't looked up (the most names, or the check stopped)
	FileNotChecked          = "not-checked"            // the check stopped first
	FileOtherPath           = "other-path"             // offered in the address box of the row with link Link
	FileOutside             = "outside"                // sends visitors outside the home network
	FileRedirectNoAnswer    = "redirect-no-answer"     // sends visitors to Target, which didn't answer (NoAnswer)
	FileRedirectNotLookedUp = "redirect-not-looked-up" // sends visitors to Target, which couldn't be looked up
	FileOtherAddress        = "other-address"          // sends visitors to Target, another machine, not followed
	FileNotFound404         = "not-found-404"          // a path whose page wasn't found
	FileGone410             = "gone-410"               // a path whose page is gone
)
