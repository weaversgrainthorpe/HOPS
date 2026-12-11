package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 126 / 142: a file check says what the file held and where every address went. Kept in the
// latest-scan tables (phase 3.7a), so it survives a restart; the next check clears it before it starts; and
// unreadable is said, never shown as none.
func TestFileCheckNotesOnResults(t *testing.T) {
	c, r, _ := newFileSitesClient(t)
	tables := settingsDBOf(t, r)
	// 127.0.0.1 is this computer (home); the two documentation addresses aren't
	// on a home network. Nothing listens on port 1.
	code, out := c.upload("http://127.0.0.1:1/\nhttp://192.0.2.7/\n198.51.100.9\n")
	if code != http.StatusOK {
		t.Fatalf("upload = %d %v", code, out)
	}
	id, _ := out["scanId"].(string)
	if id == "" {
		t.Fatalf("no check started: %v", out)
	}
	waitIdle(t, r)
	got, err := store.ReadScan(context.Background(), tables)
	if err != nil {
		t.Fatal(err)
	}
	if got.File == nil || got.File.Found != 3 {
		t.Errorf("upload facts = %+v, want found 3", got.File)
	}
	if g := got.FileGroupCounts; g[discovery.FileGroupPublic] != 2 || g[discovery.FileGroupNoAnswer] != 1 || len(got.FileEntries) != 3 {
		t.Errorf("check counts = %+v, want 3 found: 2 public, 1 didn't answer", g)
	}
	// Each says why, but a public site: listed by host name only, its group says it.
	for _, e := range got.FileEntries {
		if (e.Words == "") != (e.Group == discovery.FileGroupPublic) {
			t.Errorf("an entry's words: %+v", e)
		}
	}
	// A file check is never compared with another file's check.
	w := c.do(http.MethodGet, "/api/discovery/scans/"+id+"/diff", nil)
	if !strings.Contains(w.Body.String(), `"comparable":false`) || !strings.Contains(w.Body.String(), `"reason":"file"`) {
		t.Errorf("diff = %s", w.Body.String())
	}

	// The next check clears it before it starts: only its own address is there.
	code, out = c.upload("http://127.0.0.1:1/")
	if again, _ := out["scanId"].(string); code != http.StatusOK || again == "" {
		t.Fatalf("second upload = %d %v", code, out)
	}
	waitIdle(t, r)
	if got, err = store.ReadScan(context.Background(), tables); err != nil || len(got.FileEntries) != 1 || got.File.Found != 1 {
		t.Fatalf("after the next check: %+v, %v", got, err)
	}

	// Unreadable: said, never as none.
	if _, err := tables.Exec(`DROP TABLE scan_file_entries`); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ReadScan(context.Background(), tables); err == nil {
		t.Errorf("unreadable entries read as %+v, want an error", got.FileEntries)
	}
}
