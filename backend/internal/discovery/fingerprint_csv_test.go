package discovery

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

const csvHdr = FingerprintCSVHeader + "\n"

func iconOK(id string) (bool, error) { return id == "mywiki" || id == "mdi:cat", nil }

func claimDet(h int32) string {
	if h == 900 {
		return "Pi-hole"
	}
	return ""
}

func lineOf(t *testing.T, rep ImportReport, n int) ImportLine {
	t.Helper()
	for _, l := range rep.Lines {
		if l.Line == n {
			return l
		}
	}
	t.Fatalf("no report entry for line %d: %+v", n, rep.Lines)
	return ImportLine{}
}

func TestImportReportsEveryLine(t *testing.T) {
	withBuiltins(t, map[int32]FaviconMatch{500: {Name: "Plex", Category: CategoryOther}})
	s, _ := newDetectorStore(t)
	if err := s.AddFingerprint(Fingerprint{Hash: 100, Name: "Mine", Category: CategoryOther}, noClaim); err != nil {
		t.Fatal(err)
	}
	in := csvHdr +
		"1,Good,other,mywiki\n" + // 2 added
		"100,Again,other,\n" + // 3 admin dup
		"500,Plexy,other,\n" + // 4 builtin dup
		"900,Hole,other,\n" + // 5 detector
		"1,Repeat,other,\n" + // 6 repeat of line 2
		"abc,X,other,\n" + // 7 non-integer
		"99999999999,X,other,\n" + // 8 out of range
		"7,X,nonsense,\n" + // 9 a category this HOPS doesn't have: filed under Other, said on the line
		"8,X,other,nosuchicon\n" + // 10 icon
		"9,,other,\n" + // 11 name
		"10,X,other,,extra\n" + // 12 extra
		"11,Ok2,other,MDI:CAT\n" // 13 added, icon lowercased
	rep, err := s.ImportFingerprintsCSV(strings.NewReader(in), claimDet, iconOK)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Added != 3 || rep.Skipped != 4 || rep.Refused != 5 || rep.Added+rep.Skipped+rep.Refused != 12 || len(rep.Lines) != 12 {
		t.Fatalf("totals: %+v", rep)
	}
	want := map[int][2]string{
		2: {"added", ""}, 3: {"skipped", "Mine"}, 4: {"skipped", "Plex"}, 5: {"skipped", "Pi-hole"},
		6: {"skipped", "duplicate of line 2"}, 7: {"refused", "whole number"}, 8: {"refused", "32-bit"},
		9: {"added", `filed under Other: there is no category "nonsense"`}, 10: {"refused", "icon"}, 11: {"refused", "name"}, 12: {"refused", "extra column"},
		13: {"added", ""},
	}
	for n, w := range want {
		l := lineOf(t, rep, n)
		if l.Status != w[0] || !strings.Contains(l.Detail, w[1]) {
			t.Errorf("line %d: %+v, want %v", n, l, w)
		}
	}
	if rep.FiledUnderOther != 1 || !lineOf(t, rep, 9).FiledUnderOther || lineOf(t, rep, 2).FiledUnderOther {
		t.Errorf("filed under Other: %d, line 9 %+v", rep.FiledUnderOther, lineOf(t, rep, 9))
	}
	if !strings.Contains(rep.Summary(), "1 line was added under Other: its category isn't on this HOPS") {
		t.Errorf("summary: %q", rep.Summary())
	}
	if f, ok, _ := s.LookupFingerprint(7); !ok || f.Category != CategoryOther {
		t.Errorf("line 9 stored as %+v, want category other", f)
	}
	f, ok, _ := s.LookupFingerprint(11)
	if !ok || f.Icon != "mdi:cat" || f.Source != "imported" {
		t.Errorf("stored row: %+v", f)
	}
}

func TestImportBlankLinesCountedNotDropped(t *testing.T) {
	withBuiltins(t, nil)
	s, _ := newDetectorStore(t)
	in := csvHdr + "\n1,A,other,\n\n   \n2,B,other,\n\n"
	rep, err := s.ImportFingerprintsCSV(strings.NewReader(in), noClaim, iconOK)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Added != 2 || rep.Skipped+rep.Refused != 0 || rep.BlankLines != 4 {
		t.Fatalf("%+v", rep)
	}
	if !strings.Contains(rep.Summary(), "blank lines ignored: 4") {
		t.Errorf("summary: %q", rep.Summary())
	}
	if lineOf(t, rep, 3).Status != "added" || lineOf(t, rep, 6).Status != "added" {
		t.Errorf("line numbers must be file lines: %+v", rep.Lines)
	}
}

func TestImportHandlesBOMAndCRLFAndQuotedCommas(t *testing.T) {
	withBuiltins(t, nil)
	s, _ := newDetectorStore(t)
	in := "\xef\xbb\xbf" + FingerprintCSVHeader + "\r\n1,\"Wiki, the big one\",other,\r\n2,\"Say \"\"hi\"\"\",other,\r\n"
	rep, err := s.ImportFingerprintsCSV(strings.NewReader(in), noClaim, iconOK)
	if err != nil || rep.Added != 2 {
		t.Fatalf("%+v %v", rep, err)
	}
	if f, _, _ := s.LookupFingerprint(1); f.Name != "Wiki, the big one" {
		t.Errorf("name: %q", f.Name)
	}
	if f, _, _ := s.LookupFingerprint(2); f.Name != `Say "hi"` {
		t.Errorf("name: %q", f.Name)
	}
}

func TestImportMalformedQuoteRefusesThatLineOnly(t *testing.T) {
	withBuiltins(t, nil)
	s, _ := newDetectorStore(t)
	in := csvHdr + "1,ba\"d,other,\n2,Fine,other,\n"
	rep, err := s.ImportFingerprintsCSV(strings.NewReader(in), noClaim, iconOK)
	if err != nil || rep.Added != 1 || rep.Refused != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	if l := lineOf(t, rep, 2); l.Status != "refused" || !strings.Contains(l.Detail, "could not read") {
		t.Errorf("%+v", l)
	}
}

func rowCount(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM favicon_fingerprints`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestImportWrongHeaderRefusesFile(t *testing.T) {
	withBuiltins(t, nil)
	s, _ := newDetectorStore(t)
	for _, in := range []string{"hash,name,category\n1,A,other\n", "1,A,other,\n", "", "name,hash,category,icon\n1,A,other,\n"} {
		rep, err := s.ImportFingerprintsCSV(strings.NewReader(in), noClaim, iconOK)
		var fe *ImportFileError
		if !errors.As(err, &fe) || !strings.Contains(err.Error(), FingerprintCSVHeader) || len(rep.Lines) != 0 {
			t.Errorf("%q: %v %+v", in, err, rep)
		}
	}
	if n := rowCount(t, s); n != 0 {
		t.Errorf("DB changed: %d rows", n)
	}
}

func TestImportOver5000LinesRefusesWholeFile(t *testing.T) {
	withBuiltins(t, nil)
	s, _ := newDetectorStore(t)
	var b strings.Builder
	b.WriteString(csvHdr)
	for i := 1; i <= MaxImportLines+1; i++ {
		fmt.Fprintf(&b, "%d,N,other,\n", i)
	}
	_, err := s.ImportFingerprintsCSV(strings.NewReader(b.String()), noClaim, iconOK)
	var fe *ImportFileError
	if !errors.As(err, &fe) || fe.TooLarge {
		t.Fatalf("want a line-count refusal, got %v", err)
	}
	if n := rowCount(t, s); n != 0 {
		t.Errorf("imported %d rows from a refused file", n)
	}
	// Exactly 5000 data lines is accepted.
	b.Reset()
	b.WriteString(csvHdr)
	for i := 1; i <= MaxImportLines; i++ {
		fmt.Fprintf(&b, "%d,N,other,\n", i)
	}
	rep, err := s.ImportFingerprintsCSV(strings.NewReader(b.String()), noClaim, iconOK)
	if err != nil || rep.Added != MaxImportLines {
		t.Fatalf("5000 lines: %v %d", err, rep.Added)
	}
}

func TestImportOver1MBRefusedAsTooLarge(t *testing.T) {
	withBuiltins(t, nil)
	s, _ := newDetectorStore(t)
	big := csvHdr + strings.Repeat("x", MaxImportBytes)
	_, err := s.ImportFingerprintsCSV(strings.NewReader(big), noClaim, iconOK)
	var fe *ImportFileError
	if !errors.As(err, &fe) || !fe.TooLarge {
		t.Fatalf("got %v", err)
	}
}

func TestImportStopsAtEntryLimit(t *testing.T) {
	withBuiltins(t, nil)
	s, db := newDetectorStore(t)
	if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < ?)
		INSERT INTO favicon_fingerprints (hash, name, category, source) SELECT i, 'n' || i, 'other', 'added' FROM n`, maxFingerprints-1); err != nil {
		t.Fatal(err)
	}
	in := csvHdr + "-1,A,other,\n-2,B,other,\n-3,C,other,\n"
	rep, err := s.ImportFingerprintsCSV(strings.NewReader(in), noClaim, iconOK)
	if err != nil || rep.Added != 1 || rep.Refused != 2 {
		t.Fatalf("%+v %v", rep, err)
	}
	if l := lineOf(t, rep, 3); l.Status != "refused" || l.Detail != "entry limit reached (5000)" {
		t.Errorf("%+v", l)
	}
	if n := rowCount(t, s); n != maxFingerprints {
		t.Errorf("rows %d", n)
	}
}

func TestExportIncludesOnlyAdminRows(t *testing.T) {
	withBuiltins(t, map[int32]FaviconMatch{500: {Name: "Plex", Category: CategoryOther}})
	s, _ := newDetectorStore(t)
	s.SetIconExists(iconOK)
	if err := s.AddFingerprint(Fingerprint{Hash: -5, Name: "Mine", Category: CategoryOther, Icon: "mywiki"}, noClaim); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := s.ExportFingerprintsCSV(&buf); err != nil {
		t.Fatal(err)
	}
	want := csvHdr + "-5,Mine,other,mywiki\n"
	if buf.String() != want {
		t.Errorf("got %q want %q", buf.String(), want)
	}
	if strings.Contains(buf.String(), "Plex") {
		t.Error("built-in exported")
	}
}

func TestExportThenImportRoundTrip(t *testing.T) {
	withBuiltins(t, nil)
	a, _ := newDetectorStore(t)
	a.SetIconExists(iconOK)
	rows := []Fingerprint{
		{Hash: -5, Name: "Wiki, big", Category: CategoryOther, Icon: "mywiki"},
		{Hash: 77, Name: `Say "hi"`, Category: CategoryOther},
		{Hash: 78, Name: "=SUM(A1)", Category: CategoryOther},
		{Hash: 79, Name: "'quoted", Category: CategoryOther},
		{Hash: 80, Name: "'=x", Category: CategoryOther},
		{Hash: 81, Name: "'-Arr", Category: CategoryOther},
		{Hash: 82, Name: "=x", Category: CategoryOther},
	}
	for _, f := range rows {
		if err := a.AddFingerprint(f, noClaim); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := a.ExportFingerprintsCSV(&buf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), ",=SUM") {
		t.Errorf("formula not guarded: %q", buf.String())
	}
	b, _ := newDetectorStore(t)
	rep, err := b.ImportFingerprintsCSV(&buf, noClaim, iconOK)
	if err != nil || rep.Added != len(rows) {
		t.Fatalf("%+v %v", rep, err)
	}
	for _, f := range rows {
		got, ok, _ := b.LookupFingerprint(f.Hash)
		if !ok || got.Name != f.Name || got.Category != f.Category || got.Icon != f.Icon || got.Source != "imported" {
			t.Errorf("row %d: %+v", f.Hash, got)
		}
	}
}

func TestImportCountsStoreErrors(t *testing.T) {
	withBuiltins(t, nil)
	s, db := newDetectorStore(t)
	db.Close()
	rep, err := s.ImportFingerprintsCSV(strings.NewReader(csvHdr+"1,A,other,\n2,B,other,\nabc,C,other,\n"), noClaim, iconOK)
	if err != nil {
		t.Fatal(err)
	}
	if rep.StoreErrors != 2 {
		t.Fatalf("StoreErrors = %d, want 2 (the bad-hash line is not a store error): %+v", rep.StoreErrors, rep)
	}
	if rep.Refused != 3 || rep.Added != 0 {
		t.Fatalf("%+v", rep)
	}
}

// A picture path keeps its case on import (a file name's case matters), so an exported
// fingerprint imports back; a name is lower-cased as before (Task 68b fix round 1, GO6).
func TestImportKeepsAPicturePathsCase(t *testing.T) {
	s, _ := newDetectorStore(t)
	seen := []string{}
	exists := func(id string) (bool, error) { seen = append(seen, id); return true, nil }
	in := csvHdr + "21,Pic,other,/icons/addr-Ab12.png\n" + "22,Name,other,MDI:Server\n"
	rep, err := s.ImportFingerprintsCSV(strings.NewReader(in), claimDet, exists)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Added != 2 {
		t.Fatalf("report: %+v", rep)
	}
	f, ok, err := s.LookupFingerprint(21)
	if err != nil || !ok || f.Icon != "/icons/addr-Ab12.png" {
		t.Fatalf("picture path: %+v %v %v", f, ok, err)
	}
	if g, _, _ := s.LookupFingerprint(22); g.Icon != "mdi:server" {
		t.Fatalf("name: %q", g.Icon)
	}
}

// Task 74 (D11): the preview gives the import's report, line by line, and stores nothing.
func TestPreviewReportsAsImportAndStoresNothing(t *testing.T) {
	withBuiltins(t, map[int32]FaviconMatch{500: {Name: "Plex", Category: CategoryOther}})
	s, _ := newDetectorStore(t)
	if err := s.AddFingerprint(Fingerprint{Hash: 100, Name: "Mine", Category: CategoryOther}, noClaim); err != nil {
		t.Fatal(err)
	}
	in := csvHdr + "1,Good,other,\n" + "100,Again,other,\n" + "500,Plexy,other,\n" + "1,Repeat,other,\n" + "abc,X,other,\n"
	before, err := s.ListFingerprints()
	if err != nil {
		t.Fatal(err)
	}
	prev, err := s.PreviewFingerprintsCSV(strings.NewReader(in), noClaim, iconOK)
	if err != nil {
		t.Fatal(err)
	}
	after, err := s.ListFingerprints()
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("the preview stored something: %d rows before, %d after", len(before), len(after))
	}
	rep, err := s.ImportFingerprintsCSV(strings.NewReader(in), noClaim, iconOK)
	if err != nil {
		t.Fatal(err)
	}
	if prev.Summary() != rep.Summary() || len(prev.Lines) != len(rep.Lines) {
		t.Fatalf("preview %q, import %q", prev.Summary(), rep.Summary())
	}
	for i := range rep.Lines {
		if prev.Lines[i] != rep.Lines[i] {
			t.Errorf("line %d: preview %+v, import %+v", rep.Lines[i].Line, prev.Lines[i], rep.Lines[i])
		}
	}
}
