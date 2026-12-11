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
		scanfacts.FailRestarted, scanfacts.FailStopped}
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
	NoAnswerCauses = []string{"bad-port", "timeout", "name-not-found", "blocked", "refused", "unreachable", "closed",
		"closed-no-answer", "plain-http", "tls", "other", "name-outside"}
	// DomainWhys: why a name on Your domain gave no answer: the causes above, and the four ways its lookup
	// failed (domainlinks.go's domainLookupWhy and the name with no address).
	DomainWhys = append(append([]string(nil), NoAnswerCauses...), "dns-no-address", "dns-not-found", "dns-timeout",
		"dns-error")
	// FetchFailures: why a page stopped loading, or a redirect's page didn't answer (fetchFailWords).
	FetchFailures = []string{"too-long", "closed", "tls", "other"}
	// LeftOutReasons: why an address that answered isn't listed (leftout.go's sentences).
	LeftOutReasons = []string{"not-http", "timeout", "tls", "data", "empty", "default-page", "unfinished", "status",
		"redirect", "redirect-dead", "redirect-odd", "two-hops", "redirect-same-host", "redirect-same-host-closed",
		"host-out-of-time", "unjudged"}
	// GatewayKinds, GatewayStates: as discovery names them.
	GatewayKinds  = []string{discovery.GatewayRouter, discovery.GatewayDockerHost}
	GatewayStates = []string{discovery.GatewayChecked, discovery.GatewayNotFound, discovery.GatewayExcluded,
		discovery.GatewayNotChecked, discovery.GatewaySkipped, discovery.GatewayStopped, discovery.GatewayOutOfTime}
	// GatewayProblems: why the gateway wasn't found or wasn't checked (gateway.go's sentences).
	GatewayProblems = []string{"no-route", "unreadable", "unsupported", "test-build-off", "never-scans", "not-home",
		"loopback", "listen-only"}
	// SlowHostStops: what a machine's time ran out before: its app checks, or trying every port. Empty: it
	// didn't run out of time; only ports stopped answering.
	SlowHostStops = []string{"checks", "ports"}
	// FileGroups: as discovery names them, in the order the results page shows them.
	FileGroups = discovery.FileGroups
	// PrivateFileGroups hold names or addresses that may be public sites: a backup never holds them (Task 142).
	PrivateFileGroups = discovery.PrivateFileGroups()
	// DetectorRuleKinds: the nine lists a detector matches with (today nine JSON columns).
	DetectorRuleKinds = []string{"path", "body-contains", "title-contains", "header-key", "body-pattern",
		"title-pattern", "header-pattern", "cert-name", "cert-pattern"}
)

// fileGroupReasons is each file group's reasons, from today's file check (filecheck.go, fileaddrs.go,
// filesites.go): one kind for each sentence it writes. A group not here has no reason: behind (its value is
// the name that forwards to it), public, and no-answer (its value is a NoAnswerCauses kind).
var fileGroupReasons = []struct {
	group   string
	reasons []string
}{
	{discovery.FileGroupNotRead, []string{"too-many", "nmap-cap"}},
	{discovery.FileGroupLookup, []string{"lookup-failed", "no-address", "not-looked-up"}},
	{discovery.FileGroupNotChecked, []string{"not-checked"}},
	{discovery.FileGroupOtherPath, []string{"other-path"}},
	{discovery.FileGroupNotPage, []string{"outside", "redirect-no-answer", "two-hops", "redirect-not-looked-up",
		"other-address", "not-found-404", "gone-410",
		// WebPageProblem's reasons, the same rule a scan's fallback uses
		"not-http", "data", "empty", "default-page", "unfinished", "status", "redirect", "redirect-odd"}},
}

// FileEntryReasons is every file-entry reason, once.
var FileEntryReasons = func() []string {
	var out []string
	seen := map[string]bool{}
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
