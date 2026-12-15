package api

import (
	"database/sql"
	"os"
	"strings"
	"testing"
)

func dupIDsRouter(t *testing.T) (*apiClient, *sql.DB) {
	t.Helper()
	b, err := os.ReadFile("../configdoc/testdata/v2_dup_ids.json")
	if err != nil {
		t.Fatal(err)
	}
	router, db := setupOldHarnessForB5eSeeded(t, string(b))
	return newClient(t, router), db
}

// Review 3.6c list r4, R4-1 (controller ruling; R29 rule 1, a message about nothing of the reader's is not shown): when
// HOPS updates HOPS 2 data whose tiles, folders, tabs or dashboards HOPS 2 had mixed up (the same id twice), it tells
// them apart. Nothing a person keeps or shares holds those ids in a way that changes what it opens (a dashboard's
// address and QR code use its path; tabs, folders and tiles are in no address, bookmark, link, the Add to HOPS bookmark
// or a QR code; an exported file is read again by an import that sorts out its own ids), so nothing of the admin's
// changed and no banner says so; the log keeps the line (configdoc: "renamed duplicate id during config migration").
func TestARenamingMigrationShowsNoBanner(t *testing.T) {
	c, db := dupIDsRouter(t)
	v := getView(t, c)
	if _, has := v["migrationNotices"]; has {
		t.Fatalf("the answer still holds the old banner's list: %v", v["migrationNotices"])
	}
	for _, n := range noticesOf(t, v) {
		if text, _ := n["text"].(string); strings.Contains(text, "internal name") {
			t.Fatalf("a notice speaks of internal names: %q", text)
		}
	}
	assertUniqueIDs(t, storedDocOldForB5e(t, db)) // they were told apart
}

func TestGetConfig_NoMigrationNoticesWithoutRenames(t *testing.T) {
	router, _ := setupOldHarnessForB5e(t)
	v := getView(t, newClient(t, router))
	if _, has := v["migrationNotices"]; has {
		t.Fatalf("migrationNotices present without renames: %v", v["migrationNotices"])
	}
}
