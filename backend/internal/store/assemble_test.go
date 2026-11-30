package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// openFile opens the database file with the given options.
func openFile(t *testing.T, file, opts string) *sql.DB {
	t.Helper()
	uri, err := database.SQLiteFileURI(file, opts) // a path with "?" or "#" in it stays a path
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1) // one connection, as HOPS keeps it (database.Open), so a test can't pass on a second
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// handRows is one dashboard written straight into the tables, by hand, so Assemble is tested on rows
// that no code of this package wrote.
const handRows = `
INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES
  ('` + sha1 + `', 'image/png', 10, 1), ('` + sha2 + `', 'image/jpeg', 20, 1);
INSERT INTO icon_categories (id, name, position) VALUES (1, 'Mine', 0);
INSERT INTO background_categories (id, name, position) VALUES (1, 'Mine', 0);
INSERT INTO icons (id, builtin_key, added_at) VALUES (1, 'mdi:home', 1);
INSERT INTO icons (id, builtin_key, colour, added_at) VALUES (2, 'mdi:plex', '#aa0000', 1);
INSERT INTO icons (id, picture_sha256, name, category_id, added_by, added_at) VALUES (3, '` + sha1 + `', 'My NAS', 1, 'upload', 1);
INSERT INTO backgrounds (id, builtin_key, added_at) VALUES (1, 'preset:tech-lines.jpg', 1);
INSERT INTO backgrounds (id, picture_sha256, name, category_id, added_by, added_at) VALUES (2, '` + sha2 + `', 'Garden', 1, 'upload', 1);
INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('h1', 'Box', x'00', 1, 1);
INSERT INTO dashboards (id, name, path, position, revision, admin_only, new_item_size, header_left, header_left_text,
  header_title, header_title_text, status_checks_enabled, status_interval_minutes, animated_folder_backgrounds)
  VALUES ('d1', 'Home', '/home', 0, 7, 1, 'large', 'own', 'Left', 'own', 'Middle', 0, 5, 1);
INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d2', 'Other', '/other', 1, 1);
INSERT INTO tabs (id, dashboard_id, position, name, icon_choice, icon_id, colour, opacity, text_colour, stops_status_checks)
  VALUES ('t2', 'd1', 1, 'Second', 'none', NULL, NULL, NULL, NULL, 1),
         ('t1', 'd1', 0, 'First', 'icon', 1, '#336699', 0.5, 'light', 0),
         ('o1', 'd2', 0, 'Elsewhere', NULL, NULL, NULL, NULL, NULL, 0);
-- tab t1: a folder at (4,0) holding a pinned note and a folder holding a link; a link at (0,0); a wide note
INSERT INTO items (id, kind, tab_id, position, x, y, size, name, description, icon_choice, icon_id, icon_backing, opacity)
  VALUES ('link1', 'link', 't1', 0, 0, 0, NULL, 'Plex', 'Films', 'icon', 2, '#000', 0.25),
         ('fold1', 'folder', 't1', 1, 4, 0, 'small', 'Apps', NULL, 'icon', 3, NULL, NULL),
         ('wide', 'note', 't1', 2, 0, 20, NULL, 'Wide', NULL, NULL, NULL, NULL, NULL),
         ('scr', 'script', 't2', 0, 0, 0, NULL, 'Backup', NULL, NULL, NULL, NULL, NULL),
         ('other', 'link', 'o1', 0, 0, 0, NULL, 'Not here', NULL, NULL, NULL, NULL, NULL);
INSERT INTO folders (item_id, open, open_w, open_h, content_size, shape, show_title, stops_status_checks)
  VALUES ('fold1', 1, 14, 14, 'medium', 'simple-tab', 1, 0);
INSERT INTO items (id, kind, parent_folder_id, position, name) VALUES
  ('inner', 'folder', 'fold1', 1, 'Inner'), ('note1', 'note', 'fold1', 0, 'Read me');
INSERT INTO folders (item_id, open, max_cols, max_rows, show_title) VALUES ('inner', 0, 5, 2, 0);
INSERT INTO items (id, kind, parent_folder_id, position, name) VALUES ('link2', 'link', 'inner', 0, 'SSH');
INSERT INTO link_tiles (item_id, url, away_url, open_mode, status_check, check_timeout_seconds, check_must_contain)
  VALUES ('link1', 'https://plex.example.com', 'https://plex.example.net', 'sametab', 1, 10, 'ok'),
         ('link2', 'ssh://box.example.com', NULL, NULL, 0, NULL, NULL),
         ('other', 'https://x.example.com', NULL, NULL, 0, NULL, NULL);
INSERT INTO link_tile_up_codes (item_id, from_code, to_code) VALUES ('link1', 404, 404), ('link1', 200, 299);
INSERT INTO note_tiles (item_id, shape, pin, pin_colour, pin_place, droops) VALUES ('note1', 'pinned', 'round', '#3b82f6', 'right', 1);
INSERT INTO note_tiles (item_id, wide_w, wide_h) VALUES ('wide', 10, 3);
INSERT INTO script_tiles (item_id, helper_id, script_name, show_output, when_clicked, stop_after_minutes, signed_in_only)
  VALUES ('scr', 'h1', 'backup', 0, 'confirm', 60, 1);
INSERT INTO background_choices (id, dashboard_id, kind, opacity, slide_seconds, transition, transition_seconds)
  VALUES (1, 'd1', 'slideshow', 0.9, 30, 'crossfade', 1.5);
INSERT INTO slideshow_pictures (choice_id, position, picture_id) VALUES (1, 1, 1), (1, 0, 2);
INSERT INTO background_choices (id, tab_id, kind, colour) VALUES (2, 't1', 'colour', '#101010');
INSERT INTO background_choices (id, folder_id, kind, picture_id, fit) VALUES (3, 'fold1', 'picture', 1, 'contain');
INSERT INTO background_choices (id, tab_id, kind, colour) VALUES (4, 'o1', 'colour', '#202020');
`

const (
	sha1 = "1111111111111111111111111111111111111111111111111111111111111111"
	sha2 = "2222222222222222222222222222222222222222222222222222222222222222"
)

// handTree is handRows as the tree Assemble must give, written out by hand.
const handTree = `{
 "dashboard": {
  "id": "d1", "name": "Home", "path": "/home", "position": 0, "revision": 7, "adminOnly": true, "newItemSize": "large",
  "header": {"left": "own", "leftText": "Left", "title": "own", "titleText": "Middle"},
  "settings": {"statusChecksEnabled": false, "statusCheckIntervalMinutes": 5, "animatedFolderBackgrounds": true},
  "background": {"kind": "slideshow", "images": ["yours:2", "preset:tech-lines.jpg"], "opacity": 0.9, "interval": 30,
    "transition": "crossfade", "transitionDuration": 1.5},
  "tabs": [
   {"id": "t1", "name": "First", "icon": "mdi:home", "color": "#336699", "opacity": 0.5, "textColor": "light",
    "stopsStatusChecks": false, "background": {"kind": "colour", "color": "#101010"},
    "items": [
     {"id": "link1", "kind": "link", "placement": {"x": 0, "y": 0}, "name": "Plex", "description": "Films",
      "icon": "mdi:plex", "iconBgColor": "#000", "opacity": 0.25,
      "link": {"url": "https://plex.example.com", "awayUrl": "https://plex.example.net", "openMode": "sametab",
        "statusCheck": true, "timeoutSeconds": 10, "mustContain": "ok",
        "upCodes": [{"from": 200, "to": 299}, {"from": 404, "to": 404}]}},
     {"id": "fold1", "kind": "folder", "placement": {"x": 4, "y": 0, "w": 14, "h": 14}, "size": "small", "name": "Apps",
      "icon": "yours:3",
      "folder": {"open": true, "contentSize": "medium", "shape": "simple-tab", "showTitle": true, "stopsStatusChecks": false,
        "background": {"kind": "picture", "picture": "preset:tech-lines.jpg", "fit": "contain"},
        "items": [
         {"id": "note1", "kind": "note", "name": "Read me",
          "note": {"shape": "pinned", "pin": "round", "pinColor": "#3b82f6", "notePinAt": "right", "noteDroop": true}},
         {"id": "inner", "kind": "folder", "name": "Inner",
          "folder": {"open": false, "maxTiles": {"cols": 5, "rows": 2}, "showTitle": false, "stopsStatusChecks": false,
            "items": [
             {"id": "link2", "kind": "link", "name": "SSH", "link": {"url": "ssh://box.example.com", "statusCheck": false}}
            ]}}
        ]}},
     {"id": "wide", "kind": "note", "placement": {"x": 0, "y": 20, "w": 10, "h": 3}, "name": "Wide", "note": {"noteDroop": false}}
    ]},
   {"id": "t2", "name": "Second", "icon": "none", "stopsStatusChecks": true,
    "items": [
     {"id": "scr", "kind": "script", "placement": {"x": 0, "y": 0}, "name": "Backup",
      "script": {"computer": "h1", "action": "backup", "showOutput": false, "whenClicked": "confirm", "stopAfterMinutes": 60,
        "signedInOnly": true}}
    ]}
  ]
 },
 "icons": [
  {"ref": "mdi:home"},
  {"ref": "mdi:plex", "color": "#aa0000"},
  {"ref": "yours:3", "name": "My NAS", "address": "/pictures/` + sha1 + `.png"}
 ],
 "backgrounds": [
  {"ref": "preset:tech-lines.jpg"},
  {"ref": "yours:2", "name": "Garden", "address": "/pictures/` + sha2 + `.jpg"}
 ]
}`

// sameJSON fails the test unless got, written as JSON, is the same JSON as want.
func sameJSON(t *testing.T, got any, want string) {
	t.Helper()
	g, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var gv, wv any
	if err := json.Unmarshal(g, &gv); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &wv); err != nil {
		t.Fatalf("the wanted JSON doesn't parse: %v", err)
	}
	gs, _ := json.MarshalIndent(gv, "", " ")
	ws, _ := json.MarshalIndent(wv, "", " ")
	if string(gs) != string(ws) {
		t.Fatalf("got:\n%s\nwant:\n%s", gs, ws)
	}
}

func TestAssembleReadsEveryColumnIntoTheTree(t *testing.T) {
	db := created(t)
	if _, err := db.Exec(handRows); err != nil {
		t.Fatal(err)
	}
	tree, err := Assemble(context.Background(), db, "d1")
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, tree, handTree)
}

func TestAssembleNoDashboard(t *testing.T) {
	db := created(t)
	if _, err := Assemble(context.Background(), db, "nope"); !errors.Is(err, ErrNoDashboard) {
		t.Fatalf("got %v, want ErrNoDashboard", err)
	}
}

// An empty dashboard (no tabs) is a dashboard, written with empty lists, not nil.
func TestAssembleEmptyDashboard(t *testing.T) {
	db := created(t)
	if _, err := db.Exec(`INSERT INTO dashboards (id, name, path, position, revision) VALUES ('e', 'E', '/e', 0, 1)`); err != nil {
		t.Fatal(err)
	}
	tree, err := Assemble(context.Background(), db, "e")
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, tree, `{"dashboard": {"id": "e", "name": "E", "path": "/e", "position": 0, "revision": 1, "adminOnly": false,
		"tabs": []}, "icons": [], "backgrounds": []}`)
}

// An item stored without its kind's row is a damaged dashboard: Assemble says which item, never a
// quiet gap.
func TestAssembleDamagedItemIsAnError(t *testing.T) {
	db := created(t)
	if _, err := db.Exec(`INSERT INTO dashboards (id, name, path, position, revision) VALUES ('e', 'E', '/e', 0, 1);
INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t', 'e', 0, 'T');
INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('n', 'note', 't', 0, 0, 0, 'Lonely');`); err != nil {
		t.Fatal(err)
	}
	_, err := Assemble(context.Background(), db, "e")
	if err == nil || !strings.Contains(err.Error(), `note "Lonely"`) || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("got %v, want a damaged-dashboard error naming the note", err)
	}
}

// Reading never writes (R27): Assemble works on a database opened read-only.
func TestAssembleOnAReadOnlyDatabase(t *testing.T) {
	db := created(t)
	if _, err := db.Exec(handRows); err != nil {
		t.Fatal(err)
	}
	var file string
	if err := db.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&file); err != nil {
		t.Fatal(err)
	}
	ro := openFile(t, file, "mode=ro&_pragma=foreign_keys(1)")
	if _, err := Assemble(context.Background(), ro, "d1"); err != nil {
		t.Fatalf("Assemble on a read-only database: %v", err)
	}
}
