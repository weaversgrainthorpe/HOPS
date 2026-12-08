package api

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Fix round 30 (review r28-29).

// R29-3 (controller, 2026-12-08): the report's file says each moment exactly as the notice on screen does: the one
// formatter's words in the Date and time style, to the minute, with no zone name (a backup's time with its seconds, as
// every backup's time is shown).
func TestTheReportsFileSaysItsMomentsInTheNoticesWords(t *testing.T) {
	at := time.Date(2026, 12, 8, 15, 18, 53, 0, time.UTC)
	made := time.Date(2026, 12, 1, 9, 5, 7, 0, time.UTC)
	w := notice{Text: "HOPS restored a backup (" + store.MomentMark + "): 1 thing to look at.", At: hopstime.Stamp(at),
		AtText: store.MomentMark, Lines: []store.NoticeLine{{Text: "Backups: your backup from " + store.BackupMomentMark + " is kept",
			BackupAt: hopstime.Stamp(made), BackupAtText: store.BackupMomentMark, Group: store.LineGroups[0]}}}
	was := hopstime.Current()
	defer hopstime.Restore(was)
	hopstime.ApplyWith("UTC", "", "test")
	for style, want := range map[string][2]string{
		settings.DateStyleNamed:   {"8 Dec 2026, 15:18", "1 Dec 2026, 09:05:07"},
		settings.DateStyleNumeric: {"08/12/2026 15:18", "01/12/2026 09:05:07"},
		settings.DateStyleISO:     {"2026-12-08 15:18", "2026-12-01 09:05:07"},
		"us":                      {"Dec 8, 2026, 3:18 PM", "Dec 1, 2026, 9:05:07 AM"},
	} {
		text := reportText(w, style)
		if !strings.HasPrefix(text, "HOPS restored a backup ("+want[0]+"): 1 thing to look at.\n") {
			t.Errorf("%s: the lead isn't the notice's words: %q", style, text)
		}
		if !strings.Contains(text, "\n- Backups: your backup from "+want[1]+" is kept\n") {
			t.Errorf("%s: the backup's time isn't as the page shows it: %q", style, text)
		}
		if strings.Contains(text, "UTC") || strings.Contains(text, ":53") {
			t.Errorf("%s: a zone name or the lead's seconds: %q", style, text)
		}
	}
}

// R29-3: the file written at an upgrade is in the Date and time style set then.
func TestTheReportsFileIsInTheDateAndTimeStyle(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	if _, err := r.settings.Set(context.Background(), settings.KeyDisplayDateStyle, settings.DateStyleISO); err != nil {
		t.Fatal(err)
	}
	r.SetUpgradeOutcome(UpgradeOutcome{})
	rep := theReport(t, r.tablesNoticeList(time.Now()))
	at, ok := hopstime.Parse(rep.At)
	if !ok {
		t.Fatalf("at %q", rep.At)
	}
	b, err := os.ReadFile(filepath.Join(r.config.DataDir, store.ReportsFolder, rep.ReportFile))
	if err != nil {
		t.Fatal(err)
	}
	if want := "HOPS upgraded your data to 3.2.0 (" + hopstime.FormatMoment(at, hopstime.ShapeDateTime, settings.DateStyleISO) + "): "; !strings.HasPrefix(string(b), want) {
		t.Fatalf("the file's lead %q, want it to start %q", strings.SplitN(string(b), "\n", 2)[0], want)
	}
}

// R29-7: the notice says where the reports folder is (About HOPS shows the data folder), when the file is there and
// when it couldn't be saved.
func TestTheReportsNoticeSaysWhereTheDataFolderIs(t *testing.T) {
	where := "(About HOPS, " + plainerr.AboutButtonWhere + ", shows where it is)"
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{})
	rep := theReport(t, r.tablesNoticeList(time.Now()))
	if !strings.Contains(rep.Text, "in the reports folder of HOPS's data folder "+where+".") {
		t.Errorf("the file sentence doesn't say where: %q", rep.Text)
	}

	r2, _, _ := tablesInstall(t, "v2_basic.v31.json")
	if err := os.WriteFile(filepath.Join(r2.config.DataDir, store.ReportsFolder), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r2.SetUpgradeOutcome(UpgradeOutcome{})
	rep = theReport(t, r2.tablesNoticeList(time.Now()))
	if !strings.Contains(rep.Text, "HOPS couldn't save this report as a file in the reports folder of HOPS's data folder "+where) {
		t.Errorf("the couldn't-save sentence doesn't say where: %q", rep.Text)
	}
}

// R29-8: the file's name is in the notice's words and in the Download's own name; it isn't sent as a field no page
// reads.
func TestTheReportsFileNameIsntSentAsAField(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{})
	rep := theReport(t, r.tablesNoticeList(time.Now()))
	if rep.ReportFile == "" {
		t.Fatal("no file: the check would pass on anything")
	}
	b, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "reportFile") {
		t.Errorf("sent: %s", b)
	}
}
