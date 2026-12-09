package store

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// R29-4 (phase 3.6d): the check at start's lines of a report, each to look at and in the reader's words; damage is
// said as damage only, never also as "couldn't check".
func TestTheStartChecksReportLines(t *testing.T) {
	words := reportItemWords()
	line := func(it NoticeItem) string { return words[it.Kind](it) }
	items := StartCheckItems(database.CheckResult{Physical: database.PhysicalSound, Count: 1201,
		Findings: []database.CheckFinding{{Kind: database.FindingData}}, Unchecked: []string{"your saved data: HOPS's database was busy"}})
	if len(items) != 2 || !reportItemLookAt[items[0].Kind] || !reportItemLookAt[items[1].Kind] {
		t.Fatalf("%+v", items)
	}
	if got := line(items[0]); got != "Your saved data: HOPS checked it when it started and found 1,201 problems. HOPS changed "+
		"nothing and keeps making backups. To see the problems and what to do: Settings › Database" {
		t.Errorf("%q", got)
	}
	if got := line(items[1]); !strings.Contains(got, "(your saved data: HOPS's database was busy)") ||
		!strings.HasSuffix(got, "To check it now: Settings › Database, click Check database") {
		t.Errorf("%q", got)
	}
	one := StartCheckItems(database.CheckResult{Physical: database.PhysicalSound, Count: 1, Findings: []database.CheckFinding{{Kind: database.FindingLink}}})
	if len(one) != 1 || !strings.Contains(line(one[0]), "found 1 problem. ") || !strings.Contains(line(one[0]), "To see the problem and") {
		t.Errorf("%+v", one)
	}
	dmg := StartCheckItems(database.CheckResult{Physical: database.PhysicalDamaged, Count: 3, Unchecked: []string{"x"}})
	if len(dmg) != 1 || dmg[0].Kind != ItemCheckDamaged || !strings.Contains(line(dmg[0]), "the red notice at the top of the page") {
		t.Errorf("%+v", dmg)
	}
	if none := StartCheckItems(database.CheckResult{Physical: database.PhysicalSound, DataChecked: true}); len(none) != 0 {
		t.Errorf("%+v", none)
	}
}
