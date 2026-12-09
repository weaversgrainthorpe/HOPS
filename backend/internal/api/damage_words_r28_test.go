package api

import (
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Review R27-4 (owner, 2026-12-08: "failure technical details should go"; R4, tenet 12): the damaged-database notice
// says "HOPS's database is damaged" as every other row and page does, with no bracket of what the check found (HOPS's
// log has it, from where the damage was found; Settings › Database lists it).
func TestDamagedNotice_HasNoCheckWords(t *testing.T) {
	const found = "row 7 missing from index idx_items"
	n := backupProblemNotice(store.BackupProblem{Kind: database.ProblemDatabaseDamaged, At: hopstime.Stamp(time.Unix(1, 0)), Reason: found})
	if strings.Contains(n.Text, found) || strings.Contains(n.Text, "damaged (") {
		t.Errorf("the check's words are shown: %q", n.Text)
	}
	if !strings.HasPrefix(n.Text, "HOPS's database is damaged. ") {
		t.Errorf("notice = %q", n.Text)
	}
}
