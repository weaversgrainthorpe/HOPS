package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Task 126: a file check's results page says what Sites from a file's own
// summary used to: what the upload read, what was checked, and what was
// skipped (Diagnostics lists the skipped ones). Read from the check itself,
// so it survives a restart, and unreadable is said, never shown as none.
func TestFileCheckNotesOnResultsAndDiagnostics(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	// 127.0.0.1 is this computer (home); the two documentation addresses aren't
	// on a home network, so the upload leaves them out. Nothing listens on port 1.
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
			Upload  *struct{ Found, NewCount, Public, NotSaved int } `json:"upload"`
			Summary *struct{ Kept, Public, NoAnswer int }            `json:"summary"`
		} `json:"fileNotes"`
		FileNotesError string `json:"fileNotesError"`
	}
	w := c.do(http.MethodGet, "/api/discovery/scans/"+id, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &scan); err != nil || w.Code != http.StatusOK {
		t.Fatalf("GET scan = %d %s", w.Code, w.Body.String())
	}
	u, s := scan.FileNotes.Upload, scan.FileNotes.Summary
	if u == nil || u.Found != 3 || u.NewCount != 1 || u.Public != 2 {
		t.Errorf("upload notes = %+v, want found 3, new 1, public 2", u)
	}
	if s == nil || s.Kept != 1 || s.NoAnswer != 1 {
		t.Errorf("check counts = %+v, want 1 kept that didn't answer", s)
	}

	var diag struct {
		FileSkipped *struct {
			Internet int  `json:"internet"`
			Counted  bool `json:"counted"`
			Listed   bool `json:"listed"`
		} `json:"fileSkipped"`
	}
	w = c.do(http.MethodGet, "/api/discovery/diagnostics?scan="+id, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &diag); err != nil || w.Code != http.StatusOK {
		t.Fatalf("diagnostics = %d %s", w.Code, w.Body.String())
	}
	if d := diag.FileSkipped; d == nil || d.Internet != 2 || !d.Counted || !d.Listed {
		t.Errorf("fileSkipped = %+v, want 2 internet, counted and listed", d)
	}

	// Check again keeps no upload notes: only the check's own counts.
	w = c.do(http.MethodPost, "/api/discovery/file-sites/check", nil)
	var again struct{ ScanID string }
	_ = json.Unmarshal(w.Body.Bytes(), &again)
	if w.Code != http.StatusCreated || again.ScanID == "" {
		t.Fatalf("check again = %d %s", w.Code, w.Body.String())
	}
	waitIdle(t, r)
	w = c.do(http.MethodGet, "/api/discovery/scans/"+again.ScanID, nil)
	if !strings.Contains(w.Body.String(), `"fileNotes":{"summary"`) {
		t.Errorf("check again's notes: %s", w.Body.String())
	}

	// Deleted with its check.
	if w := c.do(http.MethodDelete, "/api/discovery/scans/"+id, nil); w.Code >= 300 {
		t.Fatalf("delete = %d %s", w.Code, w.Body.String())
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM scan_file_check WHERE scan_id = ?`, id); n != 0 {
		t.Errorf("%d notes rows left after delete", n)
	}

	// Unreadable: said on both pages, never as none.
	if _, err := db.Exec(`DROP TABLE scan_file_check`); err != nil {
		t.Fatal(err)
	}
	w = c.do(http.MethodGet, "/api/discovery/scans/"+again.ScanID, nil)
	if !strings.Contains(w.Body.String(), `"fileNotesError":"Couldn't load how many addresses this check found and skipped`) {
		t.Errorf("unreadable notes not said: %s", w.Body.String())
	}
	w = c.do(http.MethodGet, "/api/discovery/diagnostics?scan="+again.ScanID, nil)
	if !strings.Contains(w.Body.String(), `"fileSkippedError":"Couldn't load the addresses this check skipped`) {
		t.Errorf("unreadable skipped list not said: %s", w.Body.String())
	}
}
