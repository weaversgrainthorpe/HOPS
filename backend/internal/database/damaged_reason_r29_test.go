package database

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Round 29 (r28 leftover, no dead fields): Settings › Database shows no damage words of SQLite's or HOPS's beyond its
// own sentence ("HOPS's database is damaged."), so the answer sends neither the check's damagedReason nor the
// record's reason; HOPS keeps them for itself (the old manager's health) and logs SQLite's report where found.
func TestDatabaseCheckAnswerR29_SendsNoDamageReason(t *testing.T) {
	res, err := json.Marshal(dbcheck.CheckResult{Physical: dbcheck.PhysicalDamaged, DamagedReason: "part of the file can't be read"})
	if err != nil {
		t.Fatal(err)
	}
	st, err := json.Marshal(dbcheck.CheckStatus{Damaged: &dbcheck.DamageOnRecord{Reason: "part of the file can't be read", Since: "2026-12-08T10:00:00Z"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range [][]byte{res, st} {
		if strings.Contains(string(b), "can't be read") || strings.Contains(string(b), `"reason"`) || strings.Contains(string(b), "damagedReason") {
			t.Errorf("the answer still sends a damage reason nothing shows: %s", b)
		}
	}
	if !strings.Contains(string(st), `"since"`) {
		t.Errorf("the record's since is still sent (the page names it): %s", st)
	}
}
