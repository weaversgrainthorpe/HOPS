package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 5.A8b, U2 (owner 2026-12-22: "yes to backup labels"): each backup before a change records the change it came
// before, in plain words and HOPS's on-screen names, and Settings › Backups shows it.

// The backup a Save takes says which dashboard, by the name the backup holds (a rename's save: the old name), and the
// list sends it to the page.
func TestBackupBeforeASaveNamesTheDashboard(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	d := wireOf(t, h, session, "d1")
	d["name"] = "My Lab"
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, body)
	}
	var change string
	if err := db.QueryRow(`SELECT coalesce(before_change, '') FROM backups WHERE reason = 'before-save' ORDER BY id DESC LIMIT 1`).Scan(&change); err != nil {
		t.Fatal(err)
	}
	if change != `saving "Home"` {
		t.Fatalf("the backup before the save says %q, want saving \"Home\" (the name it holds)", change)
	}
	code, list, _ := getJSON(t, h, "/api/backups", session)
	rows, _ := list["backups"].([]any)
	if code != http.StatusOK || len(rows) == 0 {
		t.Fatalf("the list: %d %v", code, list)
	}
	found := false
	for _, x := range rows {
		if row := x.(map[string]any); row["reason"] == "before-save" && row["beforeChange"] == `saving "Home"` {
			found = true
		}
	}
	if !found {
		t.Fatalf("no row of the list carries the label: %v", rows)
	}
}

// Every change tablesChange lists has its own words, naming what it acts on where HOPS can read it before the change.
func TestEveryChangeHasItsBackupLabel(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, up := uploadTo(t, h, "/api/icons/upload", "router.png", "image/png", pngBytes(t), map[string]string{"name": "router"}, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, up)
	}
	icon := entryOf(t, up)["ref"].(string)
	code, cat := send(t, h, http.MethodPost, "/api/icon-categories", map[string]any{"name": "Network"}, session, csrf)
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("add category: %d %v", code, cat)
	}
	var catID int64
	if err := db.QueryRow(`SELECT id FROM icon_categories WHERE name = 'Network'`).Scan(&catID); err != nil {
		t.Fatal(err)
	}
	catRef := "yours:" + itoa(catID)
	cases := []struct {
		method, path string
		body         any
		want         string
	}{
		{"POST", "/api/dashboards", map[string]any{"name": "Media"}, `adding the dashboard "Media"`},
		{"PUT", "/api/dashboards/d1", map[string]any{"revision": 1}, `saving "Home"`},
		{"DELETE", "/api/dashboards/d1", nil, `deleting the dashboard "Home"`},
		{"POST", "/api/dashboards/delete", map[string]any{"dashboards": []any{map[string]any{"id": "d1", "revision": 1}}}, `deleting the dashboard "Home"`},
		{"POST", "/api/dashboards/delete", map[string]any{"dashboards": []any{map[string]any{"id": "d1"}, map[string]any{"id": "gone"}}}, `deleting 2 dashboards: "Home" and 1 more`},
		{"PUT", "/api/dashboards/order", map[string]any{"ids": []string{"d1"}}, "changing the order of the dashboards"},
		{"POST", "/api/dashboards/d1/duplicate", nil, `duplicating "Home"`},
		{"POST", "/api/dashboards/transfer", map[string]any{"mode": "move", "sourceId": "d1", "targetId": "gone"}, `moving from "Home" to another dashboard`},
		{"POST", "/api/dashboards/transfer", map[string]any{"mode": "copy", "sourceId": "d1", "targetId": "d1"}, `copying from "Home" to "Home"`},
		{"POST", "/api/dashboards/transfer/undo", nil, "undoing a move or copy"},
		{"POST", "/api/config/import?fileName=my-lab.json", nil, `importing "my-lab.json"`},
		{"POST", "/api/config/import", nil, "importing a file"},
		{"POST", "/api/icons/upload", nil, "uploading icons"},
		{"POST", "/api/icons/found", nil, "adding a site's own icon to your icons"},
		{"POST", "/api/icons/from-address", map[string]any{"url": "http://192.0.2.7/logo.png"}, "adding the icon at http://192.0.2.7/logo.png"},
		{"PUT", "/api/icons/" + icon, map[string]any{"name": "switch"}, `changing the icon "router"`},
		{"DELETE", "/api/icons/" + icon, nil, `deleting the icon "router"`},
		{"PUT", "/api/icons/replace-picture/" + icon, nil, `replacing the picture of the icon "router"`},
		{"PUT", "/api/icons/mdi:home", map[string]any{"name": "House"}, `changing the icon "Home"`},
		{"POST", "/api/icon-categories", map[string]any{"name": "Storage"}, `adding the icon category "Storage"`},
		{"PUT", "/api/icon-categories/" + catRef, map[string]any{"name": "Net"}, `changing the icon category "Network"`},
		{"DELETE", "/api/icon-categories/" + catRef, nil, `deleting the icon category "Network"`},
		{"POST", "/api/backgrounds", nil, "uploading backgrounds"},
		{"POST", "/api/backgrounds/from-address", map[string]any{"url": "http://192.0.2.7/sky.jpg"}, "adding the background at http://192.0.2.7/sky.jpg"},
		{"DELETE", "/api/backgrounds/yours:999", nil, "deleting a background"},
		{"PUT", "/api/backgrounds/replace-picture/yours:999", nil, "replacing the file of a background"},
		{"POST", "/api/backgrounds/categories", map[string]any{"name": "Skies"}, `adding the background category "Skies"`},
		{"DELETE", "/api/backgrounds/categories/yours:999", nil, "deleting a background category"},
		{"POST", "/api/discovery/scan/add", map[string]any{"target": map[string]any{"dashboardId": "d1"}, "ids": []int{1, 2}}, `adding 2 tiles from Discovery to "Home"`},
		{"POST", "/api/discovery/scan/add", map[string]any{"target": map[string]any{"newDashboard": map[string]any{"name": "Found"}}, "ids": []int{1}}, `adding 1 tile from Discovery to the new dashboard "Found"`},
		{"POST", "/api/discovery/detectors", map[string]any{"name": "My app"}, `adding the detector "My app"`},
		{"PATCH", "/api/discovery/detectors/core/plex", map[string]any{"enabled": false}, `switching the detector "Plex" off`},
		{"DELETE", "/api/discovery/detectors/core/plex", nil, `resetting the detector "Plex" to built-in`},
		{"POST", "/api/discovery/detectors/core/plex/keep", nil, `keeping your copy of the detector "Plex"`},
		{"POST", "/api/discovery/detectors/reset-bundled", nil, "resetting all detectors to built-in"},
		{"DELETE", "/api/discovery/detectors/yours:999", nil, "deleting a detector"},
		{"POST", "/api/discovery/categories", map[string]any{"name": "Printers"}, `adding the Discovery category "Printers"`},
		{"PATCH", "/api/discovery/categories/yours:999", map[string]any{"name": "x"}, "changing a Discovery category"},
	}
	for _, c := range cases {
		path, _, _ := strings.Cut(c.path, "?")
		if !tablesChange(c.method, path) {
			t.Errorf("%s %s: not a change that takes a backup (the case is wrong)", c.method, c.path)
			continue
		}
		var body io.Reader
		if c.body != nil {
			b, _ := json.Marshal(c.body)
			body = bytes.NewReader(b)
		}
		req := httptest.NewRequest(c.method, c.path, body)
		if got := r.backupChange(req); got != c.want {
			t.Errorf("%s %s: the label is %q, want %q", c.method, c.path, got, c.want)
		}
	}
}

// A body read for its names is put back whole for the change itself, a long one included.
func TestBackupLabelPutsTheBodyBack(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	for _, b := range [][]byte{[]byte(`{"name":"Media"}`), bytes.Repeat([]byte("x"), backupChangeBodyPeek+10)} {
		req := httptest.NewRequest(http.MethodPost, "/api/dashboards", bytes.NewReader(b))
		got := r.backupChange(req)
		rest, err := io.ReadAll(req.Body)
		if err != nil || !bytes.Equal(rest, b) {
			t.Fatalf("after the label (%q) the change reads %d bytes (%v), want the %d sent", got, len(rest), err, len(b))
		}
	}
}

// A label never quotes more than backupChangeNameChars of a name, and never a control character.
func TestBackupLabelShortensNames(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	long := strings.Repeat("a", 200) + "\n"
	b, _ := json.Marshal(map[string]any{"name": long})
	got := r.backupChange(httptest.NewRequest(http.MethodPost, "/api/dashboards", bytes.NewReader(b)))
	want := `adding the dashboard "` + strings.Repeat("a", backupChangeNameChars) + `…"`
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if len([]rune(got)) > store.BackupChangeMaxChars {
		t.Fatalf("%d characters", len([]rune(got)))
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }
