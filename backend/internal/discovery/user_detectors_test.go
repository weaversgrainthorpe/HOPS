package discovery

import (
	"errors"
	"reflect"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Your detectors, as a scan runs them: compiled from their definitions in the tables. Whether a definition can
// be saved is CheckDefinition's (detector_check_test.go) and the store's.

func TestCompileDetectorCompilesPatternsAndReportsBadOnes(t *testing.T) {
	d := defOf(1, "Pi-hole", []int{80}, scanfacts.RuleBodyPattern, "pi-?hole")
	det, err := compileDetector(d)
	if err != nil || det == nil || det.ID() != "yours:1" {
		t.Fatalf("got %v %v", det, err)
	}
	d.Rules[scanfacts.RuleBodyPattern] = []string{"("}
	if _, err := compileDetector(d); err == nil {
		t.Fatal("bad stored pattern must be reported")
	}
}

func TestCompilePatternsTrimsCertNames(t *testing.T) {
	c, err := compilePatterns(nil, nil, nil, []string{"  PiHole.Local "}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.certNames, []string{"pihole.local"}) {
		t.Errorf("got %q", c.certNames)
	}
}

// A detector with no rule left to match (a released one whose only rule was its favicon hashes has no rule rows
// in the tables) is flagged as having nothing to match, and a scan skips it with a warning that says so.
func TestUserDetectorNothingToMatch(t *testing.T) {
	hashed := scanfacts.Detector{ID: 1, Changed: true, Name: "Hashed", Confidence: ConfidenceHigh, Enabled: true}
	det, err := compileDetector(hashed)
	if err != nil {
		t.Fatal(err)
	}
	if !NothingToMatch(det) {
		t.Error("a detector with no rules is not flagged as having nothing to match")
	}
	titledDef := defOf(2, "Titled", nil, scanfacts.RuleTitleContains, "Titled app")
	titled, _ := compileDetector(titledDef)
	if NothingToMatch(titled) {
		t.Error("a detector with a title rule is flagged")
	}
	dets, warnings := detectorsForScan([]scanfacts.Detector{hashed, titledDef}, nil)
	if len(dets) != 1 || dets[0].ID() != "yours:2" {
		t.Errorf("scan detectors: %v, want only yours:2", dets)
	}
	want := scanfacts.Warning{Kind: scanfacts.WarnDetectorNothingToMatch, Subject: "Hashed"}
	if len(warnings) != 1 || warnings[0] != want {
		t.Errorf("warnings %+v, want [%+v]", warnings, want)
	}
}

// A detector whose pattern can't be used is skipped with a warning naming it.
func TestDetectorsForScanReportsABadPattern(t *testing.T) {
	d := defOf(1, "Bad", []int{80}, scanfacts.RuleBodyContains, "hello world")
	d.Rules[scanfacts.RuleBodyPattern] = []string{"("}
	dets, warns := detectorsForScan([]scanfacts.Detector{d}, nil)
	if len(dets) != 0 || len(warns) != 1 || warns[0] != (scanfacts.Warning{Kind: scanfacts.WarnDetectorBadPattern, Subject: "Bad"}) {
		t.Fatalf("dets=%v warns=%+v", dets, warns)
	}
}

// Detectors that can't be read (the tables read them all or nothing) are one warning with the reason: the
// scan runs the built-ins only, and says so.
func TestDetectorsForScanReportsTheyCouldntBeRead(t *testing.T) {
	dets, warns := detectorsForScan(nil, errors.New("sql: database is closed"))
	if len(dets) != 0 {
		t.Fatalf("dets = %v", dets)
	}
	if len(warns) != 1 || warns[0].Kind != scanfacts.WarnDetectorsUnreadable || warns[0].Detail == "" {
		t.Fatalf("warnings = %+v", warns)
	}
}
