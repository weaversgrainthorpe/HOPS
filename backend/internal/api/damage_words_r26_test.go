package api

import (
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review R26-3 (owner, 2026-12-08: "failure technical details should go", Settings › Backups named; R4): what
// SQLite's check said of a damaged database is never put into a message. Each says "HOPS's database is damaged"; the
// check's own words are in HOPS's log, written once where the damage was found.

const sqliteDamage = "row 7 missing from index sqlite_autoindex_tiles_1"

func TestNoDamagedDatabaseMessageCarriesTheChecksWords(t *testing.T) {
	texts := map[string]string{
		"Create backup's refusal": damagedBackupText(),
		"the backup-refused notice": backupProblemNotice(store.BackupProblem{Kind: database.ProblemBackupRefused,
			Trigger: store.BackupBeforeSave, At: hopstime.Stamp(time.Unix(1_800_000_000, 0)), Reason: sqliteDamage}).Text,
	}
	// The warning on a change made while the database is damaged (the backup before it was refused).
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	if err := store.RecordDatabaseDamage(t.Context(), db, 5, "full-check", sqliteDamage); err != nil {
		t.Fatal(err)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	index, _ := store.Index(t.Context(), db)
	d := wireOf(t, h, session, index[0].ID)
	code, body := send(t, h, http.MethodPut, "/api/dashboards/"+index[0].ID, saveBody(d, d["revision"]), session, csrf)
	if code != http.StatusOK {
		t.Fatalf("save: %d %v", code, body)
	}
	texts["the save's warning"] = fmt_(body["warning"])
	for what, text := range texts {
		if !strings.Contains(text, "HOPS's database is damaged") && !strings.Contains(text, "its database is damaged") {
			t.Errorf("%s doesn't say the database is damaged: %q", what, text)
		}
		if strings.Contains(text, "row 7") || strings.Contains(text, "(") && strings.Contains(text, "index") {
			t.Errorf("%s carries the check's own words: %q", what, text)
		}
	}
}
