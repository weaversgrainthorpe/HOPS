package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A clean-up that couldn't delete every old backup says how many it did delete, one said as one.
func TestACleanUpSaysHowManyOldBackupsWereDeleted(t *testing.T) {
	for deleted, want := range map[int]string{0: ")", 1: "; the other one was deleted", 2: "; the other 2 were deleted"} {
		got := backupFactProblems(store.BackupFacts{Rotation: &store.RotationFact{Deleted: deleted,
			Failed: []store.RotationFailure{{Why: "the disk wouldn't let HOPS delete it"}}}})
		if len(got) != 1 || !strings.HasSuffix(got[0].Reason, want) {
			t.Errorf("%d deleted: %+v, want it to end %q", deleted, got, want)
		}
	}
}
