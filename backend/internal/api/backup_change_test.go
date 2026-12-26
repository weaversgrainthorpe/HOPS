package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"math/rand"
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
		{"POST", "/api/icons/from-address", map[string]any{"name": "router", "dataUrl": "data:image/png;base64,AA=="}, `adding the icon "router" from an address`},
		{"POST", "/api/icons/from-address", map[string]any{"dataUrl": "data:image/png;base64,AA=="}, "adding an icon from an address"},
		{"POST", "/api/icons/from-address", map[string]any{"url": "http://192.0.2.7/logo.png?token=SECRET123"}, "adding an icon from an address"},
		{"PUT", "/api/icons/" + icon, map[string]any{"name": "switch"}, `changing the icon "router"`},
		{"DELETE", "/api/icons/" + icon, nil, `deleting the icon "router"`},
		{"PUT", "/api/icons/replace-picture/" + icon, nil, `replacing the picture of the icon "router"`},
		{"PUT", "/api/icons/mdi:home", map[string]any{"name": "House"}, `changing the icon "Home"`},
		{"POST", "/api/icon-categories", map[string]any{"name": "Storage"}, `adding the icon category "Storage"`},
		{"PUT", "/api/icon-categories/" + catRef, map[string]any{"name": "Net"}, `changing the icon category "Network"`},
		{"DELETE", "/api/icon-categories/" + catRef, nil, `deleting the icon category "Network"`},
		{"POST", "/api/backgrounds", nil, "uploading backgrounds"},
		{"POST", "/api/backgrounds/from-address", map[string]any{"name": "Sky", "dataUrl": "data:image/png;base64,AA=="}, `adding the background "Sky" from an address`},
		{"DELETE", "/api/backgrounds/yours:999", nil, "deleting a background"},
		{"PUT", "/api/backgrounds/replace-picture/yours:999", nil, "replacing a background"},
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

// From address's Preview changes nothing, so it makes no backup at all; its Add makes one, named with the name typed
// (also when the picture is far longer than the label reads) and never with an address or what is in it (Task 6.1,
// R5-1).
func TestFromAddressPreviewMakesNoBackup(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	noise := image.NewRGBA(image.Rect(0, 0, 200, 200))
	rand.New(rand.NewSource(1)).Read(noise.Pix)
	var pic bytes.Buffer
	if err := png.Encode(&pic, noise); err != nil {
		t.Fatal(err)
	}
	if pic.Len() < backupChangeBodyPeek {
		t.Fatalf("the picture is %d bytes: too short to prove a long body", pic.Len())
	}
	srv := pictureSite(t, pic.Bytes())
	made := func() []string {
		rows, err := db.Query(`SELECT coalesce(before_change, '') FROM backups WHERE reason = 'before-save' ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	for _, c := range []struct{ route, name, label string }{
		{"/api/icons/from-address", "router", `adding the icon "router" from an address`},
		{"/api/backgrounds/from-address", "Sky", `adding the background "Sky" from an address`},
	} {
		before := len(made())
		b, _ := json.Marshal(map[string]any{"url": srv.URL + "/logo.png?token=SECRET123"})
		req := httptest.NewRequest(http.MethodPost, c.route, bytes.NewReader(b))
		if _, done := r.withBackupBefore(req); done != nil {
			t.Errorf("%s: its Preview has a backup made before it", c.route)
			done(req.Context(), http.StatusBadRequest)
		}
		code, prev := send(t, h, http.MethodPost, c.route, map[string]any{"url": srv.URL + "/logo.png?token=SECRET123"}, session, csrf)
		if code != http.StatusOK {
			t.Fatalf("%s preview: %d %v", c.route, code, prev)
		}
		if got := made(); len(got) != before {
			t.Errorf("%s: a Preview left a backup: %q", c.route, got[before:])
		}
		// The page's own order: the name, then the picture.
		data, _ := json.Marshal(prev["dataUrl"])
		if code, saved := send(t, h, http.MethodPost, c.route, json.RawMessage(`{"name":"`+c.name+`","dataUrl":`+string(data)+`}`), session, csrf); code != http.StatusOK {
			t.Fatalf("%s add: %d %v", c.route, code, saved)
		}
		got := made()
		if len(got) != before+1 || got[len(got)-1] != c.label {
			t.Errorf("%s: the Add's backup is %q, want one more, %q", c.route, got[before:], c.label)
		}
	}
}

// Adding a picture that is already one of yours changes nothing (its entry keeps its name and category), so it keeps
// no backup, by any of the ways to add one, and says nothing about one (Task 6.1, R5-1).
func TestAddingAPictureAlreadyThereKeepsNoBackup(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	data := pngBytes(t)
	entries := func() string {
		var out string
		if err := db.QueryRow(`SELECT group_concat(t, ' ') FROM (
SELECT id || ':' || name || ':' || category_id || ':' || added_by || ':' || added_at AS t FROM icons WHERE picture_sha256 IS NOT NULL
UNION ALL SELECT id || ':' || name || ':' || category_id || ':' || added_by || ':' || added_at FROM backgrounds WHERE picture_sha256 IS NOT NULL)`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	backups := func() int { return tableCount(t, db, `SELECT count(*) FROM backups WHERE reason = 'before-save'`) }
	if code, b := uploadTo(t, h, "/api/icons/upload", "router.png", "image/png", data, map[string]string{"name": "router"}, session, csrf); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, b)
	}
	if code, b := uploadTo(t, h, "/api/backgrounds", "sky.png", "image/png", data, map[string]string{"name": "Sky"}, session, csrf); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, b)
	}
	made, had := backups(), entries()
	if made == 0 {
		t.Fatal("the first adds made no backup, so this test proves nothing")
	}
	address := map[string]any{"name": "Other", "dataUrl": "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)}
	for _, c := range []struct {
		what string
		add  func() (int, map[string]any)
	}{
		{"an icon uploaded again", func() (int, map[string]any) {
			return uploadTo(t, h, "/api/icons/upload", "other.png", "image/png", data, map[string]string{"name": "Other"}, session, csrf)
		}},
		{"a background uploaded again", func() (int, map[string]any) {
			return uploadTo(t, h, "/api/backgrounds", "other.png", "image/png", data, map[string]string{"name": "Other"}, session, csrf)
		}},
		{"a background from an address again", func() (int, map[string]any) {
			return send(t, h, http.MethodPost, "/api/backgrounds/from-address", address, session, csrf)
		}},
	} {
		code, b := c.add()
		if code != http.StatusOK || b["reused"] != true {
			t.Fatalf("%s: %d %v", c.what, code, b)
		}
		if n := backups(); n != made {
			t.Errorf("%s: %d more backups, want none", c.what, n-made)
			made = n
		}
		if now := entries(); now != had {
			t.Errorf("%s changed your pictures: %s, had %s", c.what, now, had)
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
