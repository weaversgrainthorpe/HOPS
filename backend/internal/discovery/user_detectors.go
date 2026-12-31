package discovery

import (
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"log/slog"
)

// compileDetector turns a definition from the tables into the matcher a scan
// runs, named as results name it (Detector.Ref). It reuses the bundled
// matcher (httpFingerprintDetector) with the same fields, so any improvement
// to it benefits the admin's detectors too.
//
// It returns an error when a pattern does not compile, so the scan says so
// rather than skipping the detector quietly.
func compileDetector(d scanfacts.Detector) (Detector, error) {
	r := d.Rules
	cp, err := compilePatterns(r[scanfacts.RuleBodyPattern], r[scanfacts.RuleTitlePattern], r[scanfacts.RuleHeaderPattern],
		r[scanfacts.RuleCertName], r[scanfacts.RuleCertPattern])
	if err != nil {
		return nil, fmt.Errorf("detector %s: %w", d.Ref(), err)
	}
	list := func(kind string) []string { return append([]string(nil), r[kind]...) }
	own := builtIn(d.BuiltinKey)
	return httpFingerprintDetector{
		bodyPatterns:   list(scanfacts.RuleBodyPattern),
		titlePatterns:  list(scanfacts.RuleTitlePattern),
		headerPatterns: list(scanfacts.RuleHeaderPattern),
		certNames:      list(scanfacts.RuleCertName),
		certPatterns:   list(scanfacts.RuleCertPattern),
		patterns:       cp,
		id:             d.Ref(),
		name:           d.Name,
		icon:           d.Icon,
		category:       d.Category,
		description:    d.Description,
		ports:          append([]int(nil), d.Ports...),
		paths:          list(scanfacts.RulePath),
		urlPath:        d.URLPath,
		bodyContains:   list(scanfacts.RuleBodyContains),
		titleContains:  list(scanfacts.RuleTitleContains),
		headerKeys:     list(scanfacts.RuleHeaderKey),
		confidence:     d.Confidence,
		// A changed copy of a built-in keeps its any-port rule (Task 110), its excluded titles, and its rule for the
		// page to open while that page is the built-in's (Task 9.11).
		anyPort:              own.anyPort,
		excludeTitleContains: own.excludeTitleContains,
		ownFolder:            own.ownFolder && d.URLPath == own.urlPath,
	}, nil
}

// MaxUserDetectors is the cap on how many detectors of yours an install can hold (the store's limit). Your
// changed copies of built-ins don't count: they are bounded by the built-ins.
const MaxUserDetectors = 200

// minSignatureLen is the minimum length of a body / title / header
// signature substring. Anything shorter is so generic it'll match
// nearly every web responder ("API", "Login") and ruin scan results.
const minSignatureLen = 4

// ValidationError is returned for a detector the admin sent that is
// refused (as opposed to a storage failure). Callers test for it with
// errors.As and show its message with a 400; anything else is a 500.
type ValidationError struct{ Reason string }

func (e *ValidationError) Error() string { return e.Reason }

func invalid(reason string) error { return &ValidationError{Reason: reason} }

// maxPatternsPerList caps each pattern / certificate-rule list.
const maxPatternsPerList = 20

// maxPatternLen caps one pattern's length.
const maxPatternLen = 200

// detectorsForScan is the switched-on definitions (defs, as read from the
// tables, or err when they couldn't be) compiled for a scan, plus the
// warnings the scan shows: none could be read (the scan runs the built-ins
// only), or one can't be used. Nothing is dropped silently.
func detectorsForScan(defs []scanfacts.Detector, err error) (dets []Detector, warnings []scanfacts.Warning) {
	if err != nil {
		slog.Warn("discovery: couldn't load your detectors", "component", "discovery", "error", err)
		return nil, []scanfacts.Warning{{Kind: scanfacts.WarnDetectorsUnreadable, Detail: plainerr.Reason(err)}}
	}
	for _, d := range defs {
		if !d.Enabled {
			continue
		}
		det, err := compileDetector(d)
		if err != nil {
			slog.Warn("discovery: a detector's patterns can't be used", "component", "discovery", "detector", d.Ref(), "error", err)
			warnings = append(warnings, scanfacts.Warning{Kind: scanfacts.WarnDetectorBadPattern, Subject: d.Name})
			continue
		}
		if NothingToMatch(det) {
			warnings = append(warnings, scanfacts.Warning{Kind: scanfacts.WarnDetectorNothingToMatch, Subject: d.Name})
			continue
		}
		dets = append(dets, det)
	}
	return dets, warnings
}

// builtInsOff are the keys of the built-ins the admin switched off (a changed copy, Off, or a built-in never
// changed, its key alone, Off): a scan runs neither the copy nor HOPS's own definition of them.
func builtInsOff(defs []scanfacts.Detector) map[string]bool {
	off := map[string]bool{}
	for _, d := range defs {
		if d.BuiltinKey != "" && !d.Enabled {
			off[d.BuiltinKey] = true
		}
	}
	return off
}

// NothingToMatch says a detector has no rule left to match a site by: no
// body, title or header text, no pattern and no certificate name. That is a
// detector whose only rule was its favicon hashes (released before 3.2; apps
// are no longer recognised by their icon, so that column is no longer read).
// It loads and is listed, flagged, but a scan skips it with a warning.
func NothingToMatch(d Detector) bool {
	hp, ok := d.(httpFingerprintDetector)
	if !ok {
		return false
	}
	return noRules(hp.bodyContains, hp.titleContains, hp.headerKeys,
		hp.bodyPatterns, hp.titlePatterns, hp.headerPatterns, hp.certNames, hp.certPatterns)
}

func noRules(lists ...[]string) bool {
	for _, l := range lists {
		if len(l) > 0 {
			return false
		}
	}
	return true
}
