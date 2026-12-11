package discovery

import (
	"database/sql"
	"errors"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"strings"
	"testing"
)

func TestValidatePattern(t *testing.T) {
	cases := []struct {
		name, p, wantErr string
	}{
		{"empty", "", "matches the empty string"},
		{"dotstar", ".*", "matches the empty string"},
		{"optional", "a?", "matches the empty string"},
		{"badsyntax", "(", "does not compile"},
		{"short", "abc", "is too short (min 4 chars)"},
		{"ok", "pi-?hole", ""},
		{"200", strings.Repeat("a", 200), ""},
		{"201", strings.Repeat("a", 201), "too long (max 200)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidatePattern(c.p)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("want ok, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("want error containing %q, got %v", c.wantErr, err)
			}
		})
	}
}

func baseUD() *UserDetector {
	return &UserDetector{ID: "user/x", Name: "X", Ports: []int{80}}
}

func TestValidateDetectorCertOnlyIsValid(t *testing.T) {
	d := baseUD()
	d.CertNames = []string{"pihole.local"}
	if err := ValidateUserDetector(d); err != nil {
		t.Fatal(err)
	}
}

func TestValidateDetectorPatternOnlyIsValid(t *testing.T) {
	d := baseUD()
	d.BodyPatterns = []string{"pi-?hole"}
	if err := ValidateUserDetector(d); err != nil {
		t.Fatal(err)
	}
}

// A detector with no rules is refused in plain words, and site icons are no
// longer offered as a rule.
func TestValidateUserDetectorNoSiteIcons(t *testing.T) {
	err := ValidateUserDetector(baseUD())
	if err == nil || !strings.Contains(err.Error(), "Add at least one thing to match") {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(strings.ToLower(err.Error()), "site icon") {
		t.Errorf("the message still offers site icons: %q", err)
	}
}

func TestValidateDetectorRefusesBadHeaderPattern(t *testing.T) {
	d := baseUD()
	d.HeaderPatterns = []string{"server"}
	if err := ValidateUserDetector(d); err == nil {
		t.Fatal("bare key must be refused")
	}
	d.HeaderPatterns = []string{"server: ^FTL"}
	if err := ValidateUserDetector(d); err != nil {
		t.Fatal(err)
	}
	d.HeaderPatterns = []string{"server: ^F"}
	if err := ValidateUserDetector(d); err == nil {
		t.Fatal("short header regexp must be refused")
	}
}

func TestValidateDetectorRefusesShortCertName(t *testing.T) {
	d := baseUD()
	d.CertNames = []string{"ab"}
	err := ValidateUserDetector(d)
	if err == nil || !strings.Contains(err.Error(), "too short") {
		t.Fatalf("got %v", err)
	}
}

func TestValidateDetectorRefusesBadCertPattern(t *testing.T) {
	d := baseUD()
	d.CertPatterns = []string{".*"}
	if err := ValidateUserDetector(d); err == nil {
		t.Fatal("want refusal")
	}
}

func TestValidateDetectorTooManyPatterns(t *testing.T) {
	lists := map[string]func(d *UserDetector, v []string){
		"body":   func(d *UserDetector, v []string) { d.BodyPatterns = v },
		"title":  func(d *UserDetector, v []string) { d.TitlePatterns = v },
		"header": func(d *UserDetector, v []string) { d.HeaderPatterns = v },
		"names":  func(d *UserDetector, v []string) { d.CertNames = v },
		"certre": func(d *UserDetector, v []string) { d.CertPatterns = v },
	}
	for name, set := range lists {
		mk := func(n int) []string {
			var v []string
			for i := 0; i < n; i++ {
				e := "abcd"
				if name == "header" {
					e = "server: abcd"
				}
				v = append(v, e)
			}
			return v
		}
		d := baseUD()
		set(d, mk(20))
		if err := ValidateUserDetector(d); err != nil {
			t.Fatalf("%s: 20 should pass: %v", name, err)
		}
		set(d, mk(21))
		err := ValidateUserDetector(d)
		if err == nil || !strings.Contains(err.Error(), "too many") {
			t.Fatalf("%s: 21 got %v", name, err)
		}
	}
}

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

func TestValidationFailuresAreTypedStorageFailuresAreNot(t *testing.T) {
	long := baseUD()
	long.Name = strings.Repeat("n", 201)
	long.BodyContains = []string{"signature"}
	emptyKey := baseUD()
	emptyKey.HeaderKeys = []string{""}
	pat := baseUD()
	pat.BodyPatterns = []string{"("}
	for name, d := range map[string]*UserDetector{"name too long": long, "empty header key": emptyKey, "bad pattern": pat} {
		err := ValidateUserDetector(d)
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Errorf("%s: %v is not a *ValidationError", name, err)
		}
	}
	if err := ValidatePattern("("); err == nil {
		t.Error("ValidatePattern accepted (")
	} else if !errors.As(err, new(*ValidationError)) {
		t.Errorf("ValidatePattern error not typed: %v", err)
	}
	if errors.As(sql.ErrConnDone, new(*ValidationError)) {
		t.Error("storage error classified as validation")
	}
}

// insertFaviconOnlyDetector stores a released (3.0/3.1) detector whose only
// rule was its favicon hashes, the column now ignored, as raw SQL.
func insertFaviconOnlyDetector(t *testing.T, db *sql.DB, id, name, hashes string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO user_detectors (id, name, ports, favicon_hashes, enabled) VALUES (?, ?, '[80]', ?, 1)`,
		id, name, hashes); err != nil {
		t.Fatal(err)
	}
}

// A released detector's favicon_hashes, readable or damaged, is ignored on
// load: never a DetectorProblem.
func TestUserDetectorFaviconHashesIgnored(t *testing.T) {
	s, db := newDetectorStore(t)
	insertFaviconOnlyDetector(t, db, "user/hashed", "Hashed", "[123]")
	insertFaviconOnlyDetector(t, db, "user/damaged", "Damaged", "[12, not json")
	got, problems, err := s.ListDetectors()
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Errorf("favicon hashes reported as problems: %+v", problems)
	}
	if len(got) != 2 {
		t.Fatalf("got %d detectors, want 2", len(got))
	}
	for _, id := range []string{"user/hashed", "user/damaged"} {
		if _, err := s.GetDetector(id); err != nil {
			t.Errorf("get %s: %v", id, err)
		}
	}
}

// A detector whose only rule was its favicon hashes loads, is flagged as
// having nothing to match, and a scan skips it with a warning that says so.
func TestUserDetectorNothingToMatch(t *testing.T) {
	s, db := newDetectorStore(t)
	insertFaviconOnlyDetector(t, db, "user/hashed", "Hashed", "[123]")
	d := baseUD()
	d.ID, d.Name, d.Enabled, d.TitleContains = "user/titled", "Titled", true, []string{"Titled app"}
	if err := s.CreateDetector(d); err != nil {
		t.Fatal(err)
	}
	u, err := s.GetDetector("user/hashed")
	if err != nil {
		t.Fatal(err)
	}
	if !NothingToMatchUser(u) {
		t.Error("a favicon-only detector is not flagged as having nothing to match")
	}
	if NothingToMatchUser(d) {
		t.Error("a stored detector with a title rule is flagged")
	}
	// In the tables, such a detector has no rule rows left.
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

// Fix round 1: the store lets an update switch a no-rules detector off, and
// refuses one that leaves it on; Create always needs a rule.
func TestUpdateDetectorNoRulesOnlyWhenOff(t *testing.T) {
	s, db := newDetectorStore(t)
	insertFaviconOnlyDetector(t, db, "user/hashed", "Hashed", "[123]")
	d, err := s.GetDetector("user/hashed")
	if err != nil {
		t.Fatal(err)
	}
	d.Enabled = true
	if err := s.UpdateDetector(d); err == nil || !strings.Contains(err.Error(), "Add at least one thing to match") {
		t.Errorf("update on: %v", err)
	}
	d.Enabled = false
	if err := s.UpdateDetector(d); err != nil {
		t.Errorf("update off: %v", err)
	}
	if err := s.DeleteDetector("user/hashed"); err != nil {
		t.Errorf("delete: %v", err)
	}
	bare := baseUD()
	if err := s.CreateDetector(bare); err == nil {
		t.Error("create with no rules, off, was accepted")
	}
}
