package api

import (
	"net/http"
	"strings"
	"testing"
)

// Task 3.12 b9: every picture of yours is at /pictures/<sha256>.<ext> since 3.11, and the upgrade, the import and
// a restore turn every old "/icons/<name>" and "/backgrounds/<name>" address into one of those (or list what they
// couldn't). So a save naming an old-folder address (typed by hand, or sent by a browser tab still open from before
// the upgrade) is refused in the words for any picture that isn't HOPS's own or one of yours, in every place a
// picture is named, by PUT and by Save as new. Nothing is stored and no backup is made.
func TestTablesSaveRefusesOldFolderAddresses(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	const lead = "Couldn't save the dashboard, nothing was changed: "
	for _, p := range outsideSavePlaces {
		for _, a := range []string{"/icons/x.png", "/backgrounds/x.jpg"} {
			d := wireOf(t, h, session, "d1")
			p.put(d, a)
			for _, how := range []struct {
				name, method, path string
				body               any
			}{
				{"PUT", http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"])},
				{"Save as new", http.MethodPost, "/api/dashboards", saveAsNewBody(d)},
			} {
				code, body := send(t, h, how.method, how.path, how.body, session, csrf)
				msg, _ := body["error"].(string)
				if code != http.StatusBadRequest || !strings.HasPrefix(msg, lead) || !strings.Contains(msg, p.words) ||
					strings.Contains(msg, "x.png") || strings.Contains(msg, "x.jpg") {
					t.Errorf("%s with %s at %q: %d %v, want 400 %q…%q", how.name, p.what, a, code, body, lead, p.words)
				} else if how.name == "PUT" {
					t.Logf("%s at %q: %s", p.what, a, msg)
				}
			}
		}
	}
	assertNothingChanged(t, db, before, "a save naming an old-folder address")
	if rows := backupRows(backupsListed(t, h, session)); len(rows) != 0 {
		t.Fatalf("a refused save made a backup: %v", rows)
	}
}
