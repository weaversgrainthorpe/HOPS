package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Round 29 (owner, 2026-12-08, "One report, not many banners"): after an upgrade, one notice says what it did, with
// its report behind Show the report and Download, and the same report in a file in the data folder.

// A report's file is one HOPS keeps for itself: UTC with a Z (tenet 13, Task 5.A8b W11).
var upgradeReportName = regexp.MustCompile(`^hops-upgrade-report-\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}Z\.txt$`)

// theReport is the one report notice among ns (it fails when there are none or two).
func theReport(t *testing.T, ns []notice) notice {
	t.Helper()
	var out []notice
	for _, n := range ns {
		if n.Report {
			out = append(out, n)
		}
	}
	if len(out) != 1 {
		t.Fatalf("%d reports, want 1: %+v", len(out), ns)
	}
	return out[0]
}

func TestAnUpgradeSaysWhatItDidInOneReport(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	ns := r.tablesNoticeList(time.Now())
	rep := theReport(t, ns)
	if !strings.HasPrefix(rep.Text, "HOPS upgraded your data to 3.2.0 ("+store.MomentMark+"): ") {
		t.Fatalf("lead: %q", rep.Text)
	}
	if rep.AtText != store.MomentMark || rep.At == "" {
		t.Fatalf("the lead's moment: %+v", rep)
	}
	if len(rep.Lines) == 0 {
		t.Fatal("no lines")
	}
	for _, l := range rep.Lines {
		if l.Group == "" {
			t.Fatalf("a line with no group: %+v", l)
		}
	}
	for _, n := range ns {
		if strings.Contains(n.Text, "changed how it stores your data") || strings.Contains(n.Text, "added the dashboard") {
			t.Fatalf("a notice of its own for something the upgrade did: %q", n.Text)
		}
	}
}

func TestTheReportIsWrittenToAFileInTheDataFolder(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{})
	rep := theReport(t, r.tablesNoticeList(time.Now()))
	if !upgradeReportName.MatchString(rep.ReportFile) {
		t.Fatalf("file name %q", rep.ReportFile)
	}
	if !strings.HasSuffix(rep.Text, ` The same report is in the file "`+rep.ReportFile+`", in `+reportsWhere+`.`) {
		t.Fatalf("the notice doesn't say the file and folder: %q", rep.Text)
	}
	if rep.Level != "" {
		t.Fatalf("level %q", rep.Level)
	}
	b, err := os.ReadFile(filepath.Join(r.config.DataDir, store.ReportsFolder, rep.ReportFile))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	if strings.Contains(text, "{") || !strings.HasPrefix(text, "HOPS upgraded your data to 3.2.0 (") {
		t.Fatalf("the file's lead: %q", text)
	}
	for _, l := range rep.Lines {
		if !strings.Contains(text, "\n  "+l.Topic+"\n  - ") {
			t.Errorf("the file lacks the heading %q:\n%s", l.Topic, text)
		}
		if !strings.Contains(text, "\n  - "+withMoments(l.Text, l.At, l.AtText, l.BackupAt, l.BackupAtText, settings.DateStyleNamed)+"\n") {
			t.Errorf("the file lacks the line %q:\n%s", l.Text, text)
		}
	}
	if !strings.Contains(text, "\nNothing to do\n") {
		t.Errorf("the file has no Nothing to do heading:\n%s", text)
	}
	// Download gives the same words.
	id := rep.ID
	rec := httptest.NewRecorder()
	r.handleNotices(rec, httptest.NewRequest(http.MethodGet, "/api/notices/"+id+"/report", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != text {
		t.Fatalf("download %d: %q\nwant %q", rec.Code, rec.Body.String(), text)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("content type %q", ct)
	}
	// Download's name is a download's: the HOPS time zone, as on screen, with no zone letter.
	if cd := rec.Header().Get("Content-Disposition"); !regexp.MustCompile(`filename="hops-upgrade-report-\d{4}-\d{2}-\d{2}-\d{6}\.txt"`).MatchString(cd) {
		t.Fatalf("content disposition %q", cd)
	}
	// A second start writes no second file.
	r.SetUpgradeOutcome(UpgradeOutcome{})
	if es, _ := os.ReadDir(filepath.Join(r.config.DataDir, store.ReportsFolder)); len(es) != 1 {
		t.Fatalf("%d files", len(es))
	}
}

func TestAReportThatCouldntBeWrittenSaysSoAndIsStillWhole(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	before := theReport(t, r.tablesNoticeList(time.Now()))
	// A file where the folder should be: the folder can't be made.
	if err := os.WriteFile(filepath.Join(r.config.DataDir, store.ReportsFolder), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.SetUpgradeOutcome(UpgradeOutcome{Reported: true}) // the start that upgraded the data
	rep := theReport(t, r.tablesNoticeList(time.Now()))
	if rep.Level != "warning" {
		t.Fatalf("level %q", rep.Level)
	}
	if !strings.Contains(rep.Text, "HOPS couldn't save this report as a file in the reports folder of HOPS's data folder") ||
		!strings.Contains(rep.Text, "Download") {
		t.Fatalf("doesn't say it: %q", rep.Text)
	}
	// Whole: every line it had, plus (since 3.6d) the start check's line, as the fixture has tiles with no address.
	had := map[string]bool{}
	for _, l := range rep.Lines {
		had[l.Text] = true
	}
	for _, l := range before.Lines {
		if !had[l.Text] {
			t.Fatalf("line lost: %q", l.Text)
		}
	}
	found := false
	for _, l := range rep.Lines {
		found = found || strings.HasPrefix(l.Text, "HOPS checked it when it started and found ")
	}
	if len(rep.Lines) != len(before.Lines)+1 || !found {
		t.Fatalf("%d lines, before %d, want the start check's line too: %+v", len(rep.Lines), len(before.Lines), rep.Lines)
	}
}

func TestAReportFileRemovedSinceIsSaid(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{})
	rep := theReport(t, r.tablesNoticeList(time.Now()))
	if err := os.Remove(filepath.Join(r.config.DataDir, store.ReportsFolder, rep.ReportFile)); err != nil {
		t.Fatal(err)
	}
	rep = theReport(t, r.tablesNoticeList(time.Now()))
	if !strings.Contains(rep.Text, `The report's file "`+rep.ReportFile+`" is no longer in `+reportsWhere) {
		t.Fatalf("%q", rep.Text)
	}
}

func TestDownloadingAReportThatIsGone(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	rec := httptest.NewRecorder()
	r.handleNotices(rec, httptest.NewRequest(http.MethodGet, "/api/notices/stored-999999/report", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("%d", rec.Code)
	}
}
