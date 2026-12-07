package database

import (
	"bytes"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

// Review 3.6c list r17, R17-2 (R29 1-7, R4): a backup whose dashboards HOPS's own check refuses is refused in plain
// words, with no id, key or "want …" in the reason; the check's own problems go to the log.
func TestRestoreRefusalOfHOPSsOwnCheckIsPlain(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE config (id INTEGER PRIMARY KEY, data TEXT);
		INSERT INTO config (id, data) VALUES (1, '{"schemaVersion":3,"dashboards":[{"id":"d1","name":"Home","partial":true}]}')`); err != nil {
		t.Fatal(err)
	}
	err = checkWholeDashboards(db)
	var ibe *InvalidBackupError
	if !errors.As(err, &ibe) {
		t.Fatalf("want refused, got %v", err)
	}
	t.Logf("RESTORE refusal (HOPS's own check): This backup can't be restored (%s), so nothing was restored.", ibe.Reason)
	if want := "it holds dashboards HOPS's own check can't accept (the details are in Settings › Logs)"; ibe.Reason != want {
		t.Errorf("got %q\nwant %q", ibe.Reason, want)
	}
	for _, bad := range []string{"\"d1\"", "want ", "partial", "index entry", "{\""} {
		if strings.Contains(ibe.Reason, bad) {
			t.Errorf("the reason shows %q", bad)
		}
	}
	if !strings.Contains(logs.String(), "marked partial") {
		t.Errorf("the problems aren't in the log:\n%s", logs.String())
	}
}
