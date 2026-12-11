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
)

// Warning kinds (Warning.Kind): what a scan warns of, and which of Warning's values each uses. Each is worded
// when shown (store's warningKinds); a kind added here needs its words there (the store's tests check that).
const (
	WarnNamesMissing              = "names-missing"               // names couldn't be looked up: Count of Total addresses
	WarnDNSSettingsUnreadable     = "dns-settings-unreadable"     // this computer's name server settings couldn't be read (Detail)
	WarnZonePartial               = "zone-partial"                // the name server of zone Subject stopped partway through its list
	WarnZoneRefused               = "zone-refused"                // the name server of zone Subject wouldn't list its names (Detail)
	WarnMDNSFailed                = "mdns-failed"                 // HOPS couldn't listen for devices that announce themselves (Detail)
	WarnMDNSPartial               = "mdns-partial"                // Count of Total questions for them couldn't be sent (Detail)
	WarnSSDPCapped                = "ssdp-capped"                 // more media devices answered than HOPS asks (Count, the most it asks)
	WarnSSDPFailed                = "ssdp-failed"                 // HOPS couldn't ask for smart TVs and media players (Detail)
	WarnSNMPPartial               = "snmp-partial"                // HOPS couldn't ask every printer, switch and UPS (Detail)
	WarnARPUnavailable            = "arp-unavailable"             // this system doesn't show which devices this computer talked to
	WarnARPFailed                 = "arp-failed"                  // HOPS couldn't read which devices this computer talked to (Detail)
	WarnDetectorsUnreadable       = "detectors-unreadable"        // your detectors couldn't be read (Detail)
	WarnDetectorUnreadable        = "detector-unreadable"         // your detector Subject (or one with no name) couldn't be read
	WarnDetectorNothingToMatch    = "detector-nothing-to-match"   // your detector Subject has nothing left to match
	WarnDetectorsPartlyUnreadable = "detectors-partly-unreadable" // some of your detectors couldn't be read (Detail)
	WarnDetectorBadPattern        = "detector-bad-pattern"        // your detector Subject has a pattern HOPS can't use
	WarnDomainUnusable            = "domain-unusable"             // the scan's Your domain isn't one HOPS can use
	WarnScanUnreadable            = "scan-unreadable"             // the scan couldn't be read when it was about to start
	WarnTargetsUnusable           = "targets-unusable"            // the scan's addresses aren't ones HOPS can scan (Detail)
	WarnNameLinkNotReverted       = "name-link-not-reverted"      // Count rows with a shared name couldn't go back to their address
	WarnNameLinkAdded             = "name-link-added"             // Count rows of a tile's shared name were added
	WarnTileNotMarked             = "tile-not-marked"             // the tile Subject couldn't be marked as having a shared name
	WarnLeftOutNotSaved           = "left-out-not-saved"          // an address left out couldn't be saved
	WarnResultNotSaved            = "result-not-saved"            // a result couldn't be saved
	WarnGatewayNotSaved           = "gateway-not-saved"           // what the gateway check found couldn't be saved
	WarnSlowHostNotSaved          = "slow-host-not-saved"         // a slow machine couldn't be saved
	WarnProgressNotSaved          = "progress-not-saved"          // the scan's progress couldn't be saved
	WarnFileNoPlan                = "file-no-plan"                // HOPS no longer had the file's addresses
	WarnFileEntriesNotSaved       = "file-entries-not-saved"      // some of the file's addresses couldn't be saved
	WarnFileCounts                = "file-counts"                 // the file check's counts (worked out from what it holds when shown)
	WarnFileCountLost             = "file-count-lost"             // HOPS lost count of Count of the file's addresses
	WarnFileCountsNotKept         = "file-counts-not-kept"        // the file check's counts couldn't be saved
	WarnUploadNotesNotKept        = "upload-notes-not-kept"       // what the upload read couldn't be saved
)

// WarningKinds is every warning kind, in the order above.
var WarningKinds = []string{WarnNamesMissing, WarnDNSSettingsUnreadable, WarnZonePartial, WarnZoneRefused, WarnMDNSFailed, WarnMDNSPartial, WarnSSDPCapped, WarnSSDPFailed, WarnSNMPPartial, WarnARPUnavailable, WarnARPFailed, WarnDetectorsUnreadable, WarnDetectorUnreadable, WarnDetectorNothingToMatch, WarnDetectorsPartlyUnreadable, WarnDetectorBadPattern, WarnDomainUnusable, WarnScanUnreadable, WarnTargetsUnusable, WarnNameLinkNotReverted, WarnNameLinkAdded, WarnTileNotMarked, WarnLeftOutNotSaved, WarnResultNotSaved, WarnGatewayNotSaved, WarnSlowHostNotSaved, WarnProgressNotSaved, WarnFileNoPlan, WarnFileEntriesNotSaved, WarnFileCounts, WarnFileCountLost, WarnFileCountsNotKept, WarnUploadNotesNotKept}
