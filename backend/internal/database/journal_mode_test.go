package database

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

func TestInitialize_RecordsNoProblemInWAL(t *testing.T) {
	path := t.TempDir() + "/hops.db"
	db, err := Initialize(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, p := range SharedBackupManager(path).Problems() {
		if p.Kind == dbcheck.ProblemJournalMode {
			t.Errorf("unexpected journal-mode problem on a normal folder: %+v", p)
		}
	}
}
