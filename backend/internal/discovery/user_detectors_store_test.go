package discovery

import (
	"database/sql"
	"reflect"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	_ "modernc.org/sqlite"
)

func newDetectorStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if err := database.RunMigrations(db); err != nil {
		t.Fatalf("migrations: %v", err)
	}
	return NewStore(db), db
}

func TestDetectorPatternsRoundTrip(t *testing.T) {
	s, db := newDetectorStore(t)
	d := baseUD()
	d.Enabled = true
	d.BodyPatterns = []string{"pi-?hole"}
	d.TitlePatterns = []string{"admin (console|panel)"}
	d.HeaderPatterns = []string{"server: nginx.*"}
	d.CertNames = []string{"pihole.local"}
	d.CertPatterns = []string{"^pve-.*"}
	if err := s.CreateDetector(d); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE user_detectors SET base_hash = 'abc123' WHERE id = ?`, d.ID); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetDetector(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name      string
		got, want []string
	}{
		{"body", got.BodyPatterns, d.BodyPatterns},
		{"title", got.TitlePatterns, d.TitlePatterns},
		{"header", got.HeaderPatterns, d.HeaderPatterns},
		{"certNames", got.CertNames, d.CertNames},
		{"certPatterns", got.CertPatterns, d.CertPatterns},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: got %v want %v", c.name, c.got, c.want)
		}
	}
	if got.BaseHash != "abc123" {
		t.Errorf("BaseHash = %q", got.BaseHash)
	}

	// Update persists changed lists, and keeps base_hash.
	got.BodyPatterns = []string{"changed-pattern"}
	got.CertPatterns = nil
	if err := s.UpdateDetector(got); err != nil {
		t.Fatal(err)
	}
	again, _ := s.GetDetector(d.ID)
	if !reflect.DeepEqual(again.BodyPatterns, []string{"changed-pattern"}) || len(again.CertPatterns) != 0 {
		t.Errorf("update not persisted: %+v", again)
	}
	if again.BaseHash != "abc123" {
		t.Errorf("update lost BaseHash: %q", again.BaseHash)
	}
	list, probs, err := s.ListDetectors()
	if err != nil || len(probs) != 0 || len(list) != 1 || list[0].CertNames[0] != "pihole.local" {
		t.Errorf("list: %v %+v", err, list)
	}
}

func TestCertNamesAreTrimmedOnSave(t *testing.T) {
	s, _ := newDetectorStore(t)
	d := baseUD()
	d.Enabled = true
	d.CertNames = []string{"  PiHole.local \t"}
	if err := s.CreateDetector(d); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetDetector(d.ID)
	if !reflect.DeepEqual(got.CertNames, []string{"PiHole.local"}) {
		t.Errorf("stored names not trimmed: %q", got.CertNames)
	}
	got.CertNames = []string{" other.local "}
	if err := s.UpdateDetector(got); err != nil {
		t.Fatal(err)
	}
	again, _ := s.GetDetector(d.ID)
	if !reflect.DeepEqual(again.CertNames, []string{"other.local"}) {
		t.Errorf("updated names not trimmed: %q", again.CertNames)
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

func TestLoadForScanReportsBadRow(t *testing.T) {
	s, db := newDetectorStore(t)
	good := baseUD()
	good.ID = "user/good"
	good.Enabled = true
	good.BodyContains = []string{"hello world"}
	if err := s.CreateDetector(good); err != nil {
		t.Fatal(err)
	}
	bad := baseUD()
	bad.ID = "user/bad"
	bad.Enabled = true
	bad.BodyContains = []string{"hello world"}
	if err := s.CreateDetector(bad); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE user_detectors SET body_patterns = 'not json' WHERE id = 'user/bad'`); err != nil {
		t.Fatal(err)
	}
	dets, warns := s.LoadUserDetectorsForScan()
	if len(dets) != 1 || dets[0].ID() != "user/good" {
		t.Fatalf("good row not loaded: %v", dets)
	}
	if len(warns) != 1 || warns[0].Kind != scanfacts.WarnDetectorUnreadable {
		t.Fatalf("warnings = %+v", warns)
	}
}

func TestLoadForScanReportsBadPatternRow(t *testing.T) {
	s, db := newDetectorStore(t)
	d := baseUD()
	d.ID = "user/badre"
	d.Enabled = true
	d.BodyContains = []string{"hello world"}
	if err := s.CreateDetector(d); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE user_detectors SET body_patterns = '["("]' WHERE id = 'user/badre'`); err != nil {
		t.Fatal(err)
	}
	dets, warns := s.LoadUserDetectorsForScan()
	if len(dets) != 0 || len(warns) != 1 || warns[0].Kind != scanfacts.WarnDetectorBadPattern {
		t.Fatalf("dets=%v warns=%+v", dets, warns)
	}
}

func TestLoadForScanReportsScanError(t *testing.T) {
	s, db := newDetectorStore(t)
	d := baseUD()
	d.ID = "user/nulled"
	d.Enabled = true
	d.BodyContains = []string{"hello world"}
	if err := s.CreateDetector(d); err != nil {
		t.Fatal(err)
	}
	// An unconvertible created_by makes the row fail to scan.
	if _, err := db.Exec(`UPDATE user_detectors SET created_by = 'x' WHERE id = 'user/nulled'`); err != nil {
		t.Fatal(err)
	}
	dets, warns := s.LoadUserDetectorsForScan()
	if len(dets) != 0 || len(warns) != 1 || warns[0].Kind != scanfacts.WarnDetectorUnreadable {
		t.Fatalf("dets=%v warns=%+v", dets, warns)
	}
}

func TestLoadForScanReportsQueryError(t *testing.T) {
	s, db := newDetectorStore(t)
	db.Close()
	dets, warns := s.LoadUserDetectorsForScan()
	if len(dets) != 0 {
		t.Fatalf("dets = %v", dets)
	}
	if len(warns) != 1 || warns[0].Kind != scanfacts.WarnDetectorsUnreadable || warns[0].Detail == "" {
		t.Fatalf("warnings = %+v", warns)
	}
}

func TestListDetectorsSurfacesCorruptRowAndKeepsGoodOnes(t *testing.T) {
	s, db := newDetectorStore(t)
	for _, id := range []string{"user/good", "user/broken"} {
		d := baseUD()
		d.ID = id
		d.Name = id
		d.Enabled = true
		d.BodyContains = []string{"hello world"}
		if err := s.CreateDetector(d); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`UPDATE user_detectors SET body_patterns = 'not json' WHERE id = 'user/broken'`); err != nil {
		t.Fatal(err)
	}
	list, probs, err := s.ListDetectors()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "user/good" {
		t.Fatalf("good row missing: %v", list)
	}
	if len(probs) != 1 || probs[0].ID != "user/broken" || !strings.Contains(probs[0].Reason, "body_patterns") {
		t.Fatalf("problems = %+v", probs)
	}
	if _, err := s.GetDetector("user/broken"); err == nil || !strings.Contains(err.Error(), "body_patterns") {
		t.Fatalf("Get of corrupt row: %v", err)
	}
	if err := s.DeleteDetector("user/broken"); err != nil {
		t.Fatalf("delete corrupt row: %v", err)
	}
	_, probs, _ = s.ListDetectors()
	if len(probs) != 0 {
		t.Fatalf("problem remains after delete: %+v", probs)
	}
}
