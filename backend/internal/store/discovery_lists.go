package store

import (
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Discovery's choice lists (design §2.11; plan phase 1.7). A list Discovery's code already keeps as Go
// constants is used from there, not copied; the lists that were sentences until now (left-out reasons, scan
// failures, gateway problems, file-entry reasons, the reasons an address gave no answer) are written here
// first, one kind for each sentence today's code writes, and worded by code when shown (discovery_words.go;
// owner, item 5: "Store the fact, word it when shown"). Scan warning kinds grow with every release, so they
// have no CHECK list: HOPS's code checks them (decision 12, warningKinds).
var (
	// ScanSources: a network scan or a check of a file (today told twice, by intensity 'file' and cidr
	// 'from-file').
	ScanSources = []string{scanfacts.SourceNetwork, scanfacts.SourceFile}
	// ScanIntensities: a network scan's intensity (a file check has none).
	ScanIntensities = []string{discovery.IntensityPassive, discovery.IntensityLight, discovery.IntensityFull}
	// ScanStates: a scan is written as running from the start, one at a time (controller, 2026-11-28: today's
	// "pending" goes), and "promoted" goes with the stored Added mark (Added is worked out live).
	ScanStates = []string{discovery.StateRunning, discovery.StateComplete, discovery.StateCancelled, discovery.StateFailed}
	// ScanFailures: why a scan failed, one kind for each of today's error_message sentences.
	ScanFailures = []string{scanfacts.FailInvalidTargets, scanfacts.FailShutdown, scanfacts.FailTimeLimit,
		scanfacts.FailRestarted, scanfacts.FailStopped, scanfacts.FailNotStarted}
	// Confidences: how sure a detector is.
	Confidences = []string{discovery.ConfidenceHigh, discovery.ConfidenceMedium, discovery.ConfidenceLow}
	// EditIconChoices: an Edit… icon choice: none, an icon, or the page's own icon (kept until Add).
	EditIconChoices = []string{"none", "icon", "page"}
	// ResultChoices: what the admin chose for a result (today's curate_state, without "promoted").
	ResultChoices = []string{"none", "ticked", "ignored"}
	// NameSources: where a result's suggested name came from (Create detector seeds a title signature only
	// from a real title).
	NameSources = []string{discovery.NameFromApp, discovery.NameFromTitle, discovery.NameFromHost, discovery.NameFromAddress}
	// DomainChecks: what trying a result's link on Your domain found. Today's "unreadable" (its JSON couldn't
	// be read back) goes: there is no JSON to misread.
	DomainChecks = []string{discovery.DomainSame, discovery.DomainNoAnswer, discovery.DomainDifferent,
		discovery.DomainRedirect, discovery.DomainOutside, discovery.DomainOutOfTime, discovery.DomainStopped,
		discovery.DomainShared, discovery.DomainUsedByPort, discovery.DomainSharedLate, discovery.DomainNotTried}
	// NoAnswerCauses: why an address gave no answer (today's lookupErrorText sentences, the file check's
	// refused port, and a name that now leads outside the home network).
	NoAnswerCauses = scanfacts.NoAnswerCauses
	// DomainWhys: why a name on Your domain gave no answer: the causes above, and the four ways its lookup
	// failed (domainlinks.go's domainLookupWhy and the name with no address).
	DomainWhys = scanfacts.DomainWhys
	// FetchFailures: why a page stopped loading, or a redirect's page didn't answer (fetchFailWords).
	FetchFailures = scanfacts.FetchFailures
	// LeftOutReasons: why an address that answered isn't listed (leftout.go's sentences).
	LeftOutReasons = scanfacts.LeftOutReasons
	// GatewayKinds, GatewayStates: as discovery names them.
	GatewayKinds  = []string{discovery.GatewayRouter, discovery.GatewayDockerHost}
	GatewayStates = []string{discovery.GatewayChecked, discovery.GatewayNotFound, discovery.GatewayExcluded,
		discovery.GatewayNotChecked, discovery.GatewaySkipped, discovery.GatewayStopped, discovery.GatewayOutOfTime}
	// GatewayProblems: why the gateway wasn't found or wasn't checked.
	GatewayProblems = scanfacts.GatewayProblems
	// SlowHostStops: what a machine's time ran out before: its app checks, or reading every page. Empty: it
	// didn't run out of time; only ports stopped answering.
	SlowHostStops = scanfacts.SlowHostStops
	// FileGroups: as discovery names them, in the order the results page shows them.
	FileGroups = discovery.FileGroups
	// DetectorRuleKinds: the nine lists a detector matches with (today nine JSON columns).
	DetectorRuleKinds = scanfacts.DetectorRuleKinds
)

// fileGroupReasons is each file group's reasons, as the file check writes them (scanfacts' file reasons, and
// WebPageProblem's left-out reasons for an address that answered without a page). A group not here has no
// reason: behind (its value is the name that forwards to it) and no-answer (its value is a NoAnswerCauses
// kind).
var fileGroupReasons = []struct {
	group   string
	reasons []string
}{
	{discovery.FileGroupNotRead, []string{scanfacts.FileNotReadTooMany, scanfacts.FileNotReadNmapCap}},
	{discovery.FileGroupLookup, []string{scanfacts.FileLookupFailed, scanfacts.FileNameNotFound, scanfacts.FileNoAddress, scanfacts.FileNotLookedUp,
		scanfacts.FileNameBlocked}},
	{discovery.FileGroupNotChecked, []string{scanfacts.FileNotChecked, scanfacts.FileAddressLimit, scanfacts.FileTestBuildOnly,
		// the computer the file was written on, a site the proxy turns off (phase 3.7c d6)
		scanfacts.FileThisComputer, scanfacts.FileTurnedOff,
		// a favourite that isn't a website (phase 3.7c d2)
		scanfacts.FileFavouriteScript, scanfacts.FileFavouriteList, scanfacts.FileFavouriteBrowser, scanfacts.FileFavouriteFile,
		scanfacts.FileFavouriteOther, scanfacts.FileFavouriteEmpty, scanfacts.FileFavouriteUnreadable}},
	{discovery.FileGroupSamePage, []string{scanfacts.FileSamePage}},
	{discovery.FileGroupNotPage, []string{scanfacts.FileOutside, scanfacts.FileRedirectNoAnswer, scanfacts.LeftOutTwoHops,
		scanfacts.FileRedirectNotLookedUp, scanfacts.FileOtherAddress, scanfacts.FileNotFound404, scanfacts.FileGone410,
		scanfacts.FileIntoHome, scanfacts.FileTestBuildOnly,
		// WebPageProblem's reasons, the same rule a scan's fallback uses
		scanfacts.LeftOutNotHTTP, scanfacts.LeftOutData, scanfacts.LeftOutEmpty, scanfacts.LeftOutDefaultPage,
		scanfacts.LeftOutUnfinished, scanfacts.LeftOutStatus, scanfacts.LeftOutRedirect, scanfacts.LeftOutRedirectOdd}},
}

// FileEntryReasons is every file-entry reason, once: each group's, and the one every group may have, a copy of an
// address the file already has (scanfacts.FileCopy), listed with what happened to the first, as HOPS treats an
// address the file has more than once as one.
var FileEntryReasons = func() []string {
	out := []string{scanfacts.FileCopy}
	seen := map[string]bool{scanfacts.FileCopy: true}
	for _, g := range fileGroupReasons {
		for _, r := range g.reasons {
			if !seen[r] {
				seen[r] = true
				out = append(out, r)
			}
		}
	}
	return out
}()
