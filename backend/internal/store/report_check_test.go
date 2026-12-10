package store

import (
	"context"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// R29-4 (phase 3.6d): the check at start's lines of a report, each to look at and in the reader's words; damage is
// said as damage only, never also as "couldn't check".
func TestTheStartChecksReportLines(t *testing.T) {
	words := reportItemWords()
	line := func(it NoticeItem) string { return words[it.Kind](it) }
	items := StartCheckItems(database.CheckResult{Physical: database.PhysicalSound, Count: 1201,
		Findings:       []database.CheckFinding{{Kind: database.FindingData}},
		Unchecked:      []string{"your saved data: HOPS's database was busy"},
		UncheckedFacts: []database.UncheckedFact{{Part: database.PartData, Why: CheckWhyBusy, Detail: "database is locked"}}})
	if len(items) != 2 || !reportItemLookAt[items[0].Kind] || !reportItemLookAt[items[1].Kind] {
		t.Fatalf("%+v", items)
	}
	// Review 3.6d D7a: in a report that lists what HOPS changed, the check says it changed nothing itself.
	if got := line(items[0]); got != "Your saved data: HOPS checked it when it started and found 1,201 problems. The check "+
		"changed nothing, and HOPS keeps making backups. To see the problems and what to do: Settings › Database" {
		t.Errorf("%q", got)
	}
	// Review 3.6d D2: a typed fact (which part, why as a kind; the raw words only as its Detail), said as Settings ›
	// Backups says it: the file was checked and is sound, so never "doesn't know whether it is sound".
	if items[1].Subject != database.PartData || items[1].Detail != "database is locked" {
		t.Errorf("not a typed fact: %+v", items[1])
	}
	if got := line(items[1]); got != "Your saved data: HOPS couldn't check it when it started, because HOPS's database was "+
		"busy. The database file itself was checked and is sound. To check it now: Settings › Database, click Check database" {
		t.Errorf("%q", got)
	}
	one := StartCheckItems(database.CheckResult{Physical: database.PhysicalSound, Count: 1, Findings: []database.CheckFinding{{Kind: database.FindingLink}}})
	if len(one) != 1 || !strings.Contains(line(one[0]), "found 1 problem. ") || !strings.Contains(line(one[0]), "To see the problem and") {
		t.Errorf("%+v", one)
	}
	// Review 3.6d D7b: the damaged line says how to put it right itself (the downloaded file has no red notice): the red
	// notice's own steps, the moment marked for the report's time.
	dmg := StartCheckItems(database.CheckResult{Physical: database.PhysicalDamaged, Count: 3, Unchecked: []string{"x"}})
	if len(dmg) != 1 || dmg[0].Kind != ItemCheckDamaged {
		t.Fatalf("%+v", dmg)
	}
	if got := line(dmg[0]); got != "Your database: HOPS checked it when it started and found it damaged. Restore a recent "+
		"backup: on Settings › Backups, click "+database.RestoreButton+" on the row of one from before "+MomentMark+". Until then "+
		"HOPS keeps running, makes no new backups and deletes no old ones. What the check found is on Settings › Database" {
		t.Errorf("%q", got)
	}
	if none := StartCheckItems(database.CheckResult{Physical: database.PhysicalSound, DataChecked: true}); len(none) != 0 {
		t.Errorf("%+v", none)
	}
}

// Review 3.6d D2: each reason a part couldn't be checked, in words; no nested brackets, no pointer to Settings › Logs
// (the report outlives the log), and the file that wasn't checked is the one line, saying HOPS doesn't know whether the
// database is sound.
func TestTheStartChecksCouldntCheckLines(t *testing.T) {
	words := reportItemWords()
	line := func(it NoticeItem) string { return words[it.Kind](it) }
	for _, why := range checkWhys {
		if why == CheckWhyNotTried { // only after the file couldn't be checked: the file's line (below)
			continue
		}
		for _, part := range []string{database.PartLinks, database.PartData} {
			it := StartCheckItems(database.CheckResult{Physical: database.PhysicalSound,
				UncheckedFacts: []database.UncheckedFact{{Part: part, Why: why}}})
			if len(it) != 1 || !reportItemLookAt[it[0].Kind] {
				t.Fatalf("%s %s: %+v", why, part, it)
			}
			w := line(it[0])
			if strings.Contains(w, "Logs") || strings.Count(w, "(") > 1 || strings.Contains(w, "doesn't know") ||
				!strings.Contains(w, "The database file itself was checked and is sound.") || !strings.Contains(w, ", because ") {
				t.Errorf("%s %s: %q", why, part, w)
			}
		}
	}
	file := StartCheckItems(database.CheckResult{Physical: database.PhysicalUnchecked, UncheckedFacts: []database.UncheckedFact{
		{Part: database.PartFile, Why: CheckWhyNotOpened, Detail: "unable to open database file"},
		{Part: database.PartLinks, Why: CheckWhyNotTried}, {Part: database.PartData, Why: CheckWhyNotTried}}})
	if len(file) != 1 {
		t.Fatalf("%+v", file)
	}
	if got := line(file[0]); got != "Your database: HOPS couldn't check it when it started, because HOPS couldn't open its "+
		"database file, so it doesn't know whether it is sound. To check it now: Settings › Database, click Check database" {
		t.Errorf("%q", got)
	}
	if w := line(NoticeItem{Kind: ItemCheckUnchecked + "-" + CheckWhyNotTried, Subject: database.PartData}); !strings.Contains(w,
		"because the database file couldn't be checked first, so it doesn't know whether it is sound") {
		t.Errorf("%q", w)
	}
	links := StartCheckItems(database.CheckResult{Physical: database.PhysicalSound,
		UncheckedFacts: []database.UncheckedFact{{Part: database.PartLinks, Why: CheckWhyReadFailed}}})
	if got := line(links[0]); got != "Your saved data: HOPS couldn't check the links between its records when it started, "+
		"because a read of the database failed. The database file itself was checked and is sound. To check them now: "+
		"Settings › Database, click Check database" {
		t.Errorf("%q", got)
	}
}

// Review 3.6d-fixes E1: when the pictures check couldn't look at a picture's file (the pictures folder not readable),
// the data part's line says that, never "a read of the database failed" (nothing in the database failed), and the
// line keeps the technical side (the step and the system's own words) as its Detail, not the plain words again.
func TestAPicturesCheckThatCantReadTheFilesSaysSoInTheStartChecksLine(t *testing.T) {
	f := checkFixture(t)
	f.p.ops.stat = func(path string) (os.FileInfo, error) {
		return nil, &fs.PathError{Op: "stat", Path: path, Err: syscall.EACCES}
	}
	res := DatabaseCheck{DB: f.db, Pictures: f.p, Trigger: database.CheckAtStart}.Run(context.Background())
	if res.Physical != database.PhysicalSound || len(res.UncheckedFacts) != 1 || res.UncheckedFacts[0].Part != database.PartData {
		t.Fatalf("physical %q, unchecked %+v: want only the saved data unchecked", res.Physical, res.UncheckedFacts)
	}
	if len(res.Unchecked) != 1 || !strings.Contains(res.Unchecked[0], "HOPS couldn't read the files in its pictures folder") {
		t.Errorf("page words %q: want the pictures folder named", res.Unchecked)
	}
	items := StartCheckItems(res)
	if len(items) != 1 {
		t.Fatalf("%+v", items)
	}
	if d := items[0].Detail; !strings.Contains(d, "looking for a picture's file") || !strings.Contains(d, "permission denied") {
		t.Errorf("detail %q: want the step and the system's own words", d)
	}
	words := reportItemWords()
	if got := words[items[0].Kind](items[0]); got != "Your saved data: HOPS couldn't check it when it started, because HOPS "+
		"couldn't read the files in its pictures folder. The database file itself was checked and is sound. To check it "+
		"now: Settings › Database, click Check database; if it can't again, check that HOPS can use its data folder "+
		"(About HOPS, the ⓘ in the top bar, or in its ☰ menu, shows where it is)" {
		t.Errorf("%q", got)
	}
}
