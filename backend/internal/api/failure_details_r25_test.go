package api

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Owner, 2026-12-08: "failure technical details should go" (fix round 25). No failure screen has a Details fold, so
// nothing sends one its words: a notice, a problem on Settings › Backups, a finding of Check database and the shown
// notice they come from carry no technical field (no dead fields), and an unreadable Discovery detector is sent by its
// name alone. The technical side is in HOPS's log, written once when the failure happens (the tests beside each).
func TestFailureAnswersCarryNoTechnicalWords(t *testing.T) {
	for _, c := range []struct {
		name string
		typ  reflect.Type
	}{
		{"a notice (store.Notice)", reflect.TypeOf(store.Notice{})},
		{"a stored notice as shown (store.ShownNotice)", reflect.TypeOf(store.ShownNotice{})},
		{"a problem on Settings › Backups (store.BackupProblem)", reflect.TypeOf(store.BackupProblem{})},
		{"the old manager's backup problem (database.BackupProblem)", reflect.TypeOf(database.BackupProblem{})},
		{"a finding of Check database (database.CheckFinding)", reflect.TypeOf(database.CheckFinding{})},
	} {
		if f, ok := c.typ.FieldByName("Detail"); ok {
			t.Errorf("%s still has a field for the technical words (%s, json %q): the screen shows none", c.name, f.Name, f.Tag.Get("json"))
		}
	}
	b, err := json.Marshal(discovery.DetectorProblem{ID: "user/x", Name: "Router", Reason: "sql: Scan error on column 3"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "reason") || strings.Contains(string(b), "Scan error") {
		t.Errorf("an unreadable detector is sent with its technical reason: %s", b)
	}
}
