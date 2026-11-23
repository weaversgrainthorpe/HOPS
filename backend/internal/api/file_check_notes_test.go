package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Task 126 / 142: a file check's results page says what the file held and
// where every address went. Read from the check itself, so it survives a
// restart, and unreadable is said, never shown as none.
func TestFileCheckNotesOnResults(t *testing.T) {
	c, r, db := newFileSitesClient(t)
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

	var scan struct {
		FileNotes struct {
			Upload  *struct{ Found, NotRead int }          `json:"upload"`
			Summary *struct{ Found, Public, NoAnswer int } `json:"summary"`
			Groups  map[string]struct {
				Total int `json:"total"`
			} `json:"groups"`
		} `json:"fileNotes"`
		FileNotesError string `json:"fileNotesError"`
	}
	w := c.do(http.MethodGet, "/api/discovery/scans/"+id, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &scan); err != nil || w.Code != http.StatusOK {
		t.Fatalf("GET scan = %d %s", w.Code, w.Body.String())
	}
	u, s := scan.FileNotes.Upload, scan.FileNotes.Summary
	if u == nil || u.Found != 3 {
		t.Errorf("upload notes = %+v, want found 3", u)
	}
	if s == nil || s.Found != 3 || s.Public != 2 || s.NoAnswer != 1 {
		t.Errorf("check counts = %+v, want 3 found: 2 public, 1 didn't answer", s)
	}
	if g := scan.FileNotes.Groups; g["public"].Total != 2 || g["no-answer"].Total != 1 {
		t.Errorf("groups = %+v", g)
	}
	// A file check is never compared with another file's check.
	w = c.do(http.MethodGet, "/api/discovery/scans/"+id+"/diff", nil)
	if !strings.Contains(w.Body.String(), `"comparable":false`) || !strings.Contains(w.Body.String(), `"reason":"file"`) {
		t.Errorf("diff = %s", w.Body.String())
	}

	// Deleted with its check.
	if w := c.do(http.MethodDelete, "/api/discovery/scans/"+id, nil); w.Code >= 300 {
		t.Fatalf("delete = %d %s", w.Code, w.Body.String())
	}
	for _, table := range []string{"scan_file_check", "scan_file_entries"} {
		if n := countRows(t, db, `SELECT COUNT(*) FROM `+table+` WHERE scan_id = ?`, id); n != 0 {
			t.Errorf("%d %s rows left after delete", n, table)
		}
	}

	// Unreadable: said, never as none.
	code, out = c.upload("http://127.0.0.1:1/")
	again, _ := out["scanId"].(string)
	if code != http.StatusOK || again == "" {
		t.Fatalf("second upload = %d %v", code, out)
	}
	waitIdle(t, r)
	if _, err := db.Exec(`DROP TABLE scan_file_check`); err != nil {
		t.Fatal(err)
	}
	w = c.do(http.MethodGet, "/api/discovery/scans/"+again, nil)
	if !strings.Contains(w.Body.String(), `"fileNotesError":"Couldn't load how many addresses this check found and skipped`) {
		t.Errorf("unreadable notes not said: %s", w.Body.String())
	}
}
