package store

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// fixture is one valid row in every table (two where a rule needs both forms), with the optional
// columns filled where they can be, so that changing one value breaks one rule. Made-up names only.
var fixture = []string{
	`INSERT INTO picture_files VALUES ('` + shaA + `', 'image/png', 10, 1), ('` + shaB + `', 'image/jpeg', 20, 1)`,
	`INSERT INTO icon_categories VALUES (1, NULL, 'Mine', NULL, NULL, 0)`,
	`INSERT INTO background_categories VALUES (1, NULL, 'Mine', NULL, NULL, 0)`,
	`INSERT INTO discovery_categories VALUES (1, 'media', NULL, NULL, NULL, NULL)`,
	`INSERT INTO icons VALUES (1, 'mdi:home', NULL, NULL, NULL, NULL, 1), (2, NULL, '` + shaA + `', 'Plex', 1, 'upload', 1)`,
	`INSERT INTO backgrounds VALUES (1, NULL, '` + shaB + `', 'Beach', 1, 'upload', 1), (2, 'preset:sunset.jpg', NULL, NULL, NULL, NULL, 1)`,
	`INSERT INTO dashboards VALUES ('d1', 'Home', '/home', 0, 1, 0, 'medium', 'own', 'Left', 'own', 'My title', 0, 5, 10, 15, 1)`,
	`INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d2', 'Media', '/media', 1, 1)`,
	`INSERT INTO helpers VALUES ('h1', 'NAS', x'01', 1, 2, 3, 3, 1, 'linux', 'amd64', '1.0.0', 'hops', 0, 0, 0, 0, 0, 4)`,
	`INSERT INTO tabs VALUES ('t1', 'd1', 0, 'Main', 'icon', 1, '#123', '#456', 0.5, 0.5, 0.5, 'light', 0)`,
	`INSERT INTO items VALUES ('f1', 'folder', 't1', NULL, 0, 0, 0, 'medium', 'Media', NULL, NULL, NULL, '#111', '#222', 0.5, 0.5, 0.5, 'light')`,
	`INSERT INTO folders VALUES ('f1', 'folder', 1, 8, 8, 'medium', 'one', NULL, NULL, 'folder-flat', 'left', 'contents', 1, 0)`,
	`INSERT INTO items VALUES ('l1', 'link', 't1', NULL, 1, 8, 0, 'medium', 'Plex', 'Films', 'icon', 2, NULL, NULL, NULL, NULL, NULL, NULL)`,
	`INSERT INTO link_tiles VALUES ('l1', 'link', 'http://nas.example.lan', 'http://nas.example.com', 'newtab', 1, 5, 'OK')`,
	`INSERT INTO link_tile_up_codes VALUES ('l1', 200, 299)`,
	`INSERT INTO items VALUES ('n1', 'note', NULL, 'f1', 0, NULL, NULL, NULL, 'Note', NULL, 'none', NULL, NULL, NULL, NULL, NULL, NULL, NULL)`,
	`INSERT INTO note_tiles VALUES ('n1', 'note', 'pinned', 'push', '#abc', 'brass', 'left', 1, NULL, NULL, NULL, 6, 4)`,
	`INSERT INTO items VALUES ('s1', 'script', 't1', NULL, 2, 16, 0, 'small', 'Back up', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL)`,
	`INSERT INTO script_tiles VALUES ('s1', 'script', 'h1', 'backup.sh', 1, 'run', 5, 1)`,
	`INSERT INTO background_choices VALUES (1, 'd1', NULL, NULL, 'picture', NULL, 1, 0.5, 'cover', 0.5, 5, NULL, NULL, NULL),
		(2, NULL, 't1', NULL, 'slideshow', NULL, NULL, 1, 'contain', 0.2, 2, 10, 'crossfade', 1.5),
		(3, NULL, NULL, 'f1', 'picture', NULL, 1, 1, NULL, NULL, NULL, NULL, NULL, NULL),
		(4, 'd2', NULL, NULL, 'colour', '#000', NULL, 1, NULL, NULL, NULL, NULL, NULL, NULL)`,
	`INSERT INTO slideshow_pictures VALUES (2, 0, 1)`,
	`INSERT INTO tile_status VALUES ('l1', 1, 20, 'code', 503, 1, NULL)`,
	`INSERT INTO trusted_proxies VALUES ('192.168.1.0/24')`,
	`INSERT INTO host_names VALUES ('hops.example.lan')`,
	`INSERT INTO syslog_certificates VALUES (0, '-----BEGIN CERTIFICATE-----x')`,
	`INSERT INTO backup_picture_sets VALUES (1)`,
	`INSERT INTO backup_set_pictures VALUES (1, '` + shaA + `')`,
	`INSERT INTO backups VALUES (1, 'hops-backup-2026-11-28_14-02-00Z.db.gz', 1, NULL, 'before-upgrade', '3.2.0', NULL, 1, 0, 0, NULL, NULL, 100, '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef', 1)`,
	`INSERT INTO backup_picture_names VALUES (1, 'icons/a.png', '` + shaA + `')`,
	`INSERT INTO db_health VALUES (1, 1, 'sound', NULL, NULL, NULL)`,
	`INSERT INTO notices VALUES (1, 'backup-failed', 'hops-backup-x', 1, 1, 1, 'disk full')`,
	`INSERT INTO notice_items VALUES (1, 0, 'Plex', 'missing', NULL)`,
	`INSERT INTO upgrade_changes VALUES (1, 0, 'clamped', 'link', 'l1', 'Plex', 'Home', 'Main', 'Apps', 'background', 'opacity', 'too-big', 'generic-icon', '1.5', 'number', '1', 'number', 2, 'cause', 0, 1764482400000),
		(1, 1, 'unknown-value', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, 'true', 'yes-no', '2,-', 'per-page', NULL, NULL, 0, NULL),
		(1, 2, 'unknown-value', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, '26', 'picture-data', '4,4', 'size', NULL, NULL, 0, NULL),
		(1, 3, 'unknown-value', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, '26', 'picture-data', 'false', 'yes-no', NULL, NULL, 0, NULL),
		(1, 4, 'unknown-value', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, '1,2', 'size', '7', 'number', NULL, NULL, 0, NULL)`,
	`INSERT INTO upgrade_change_moved VALUES (1, 0, 0, 'l1', 'Plex', 'link', 6, 9)`,
	`INSERT INTO once_done VALUES ('first-start', 1)`,
	`INSERT INTO data_facts VALUES (1, '3.2.0', 1)`,
	`INSERT INTO admin VALUES (1, 'admin', 'hash', 0)`,
	`INSERT INTO sessions VALUES (x'aa', 1, 1, 2)`,
	`INSERT INTO server_secrets VALUES ('csrf', x'bb', 1)`,
	`INSERT INTO version_check VALUES (1, 1, 'ok', NULL, '3.2.0', 'https://example.com/release', 1)`,
	`INSERT INTO helper_codes VALUES (x'cc', 1, NULL)`,
	`INSERT INTO helper_move_keys VALUES ('h1', x'dd')`,
	`INSERT INTO picture_removals VALUES (1, 1, 'import', 'old.json', 0, 0)`,
	`INSERT INTO removed_pictures VALUES (1, 0, 'icon', 'https://example.com/a.png', 'missing')`,
	`INSERT INTO removed_picture_uses VALUES (1, 0, 0, 'Home', 'the icon category "Mine"', NULL, NULL, NULL, 'icon_categories', 1)`,
	// §2.11: a thin built-in, a changed built-in stored whole (decision 9) and one of yours.
	`INSERT INTO detectors VALUES (1, 'core/plex', NULL, NULL, NULL, NULL, NULL, NULL, NULL, 1, 0, NULL, 1, 1),
		(2, 'core/sonarr', 'Sonarr', 'TV', 'icon', 1, 1, '/web', 'high', 1, 1, '0123456789abcdef', 1, 2),
		(3, NULL, 'My app', NULL, 'none', NULL, NULL, NULL, 'medium', 0, 1, NULL, 1, 1)`,
	`INSERT INTO detector_ports VALUES (2, 8989), (3, 8080)`,
	`INSERT INTO detector_rules VALUES (2, 'path', 0, '/api'), (3, 'body-contains', 0, 'My app')`,
	`INSERT INTO scan VALUES (1, 'network', '192.168.1.0/24', 'light', 'example.lan', 'failed', 1, 2, 10, 5, 'time-limit',
		30, 0, 77, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL)`,
	`INSERT INTO scan_hosts VALUES ('192.168.1.10', 'nas'), ('192.168.1.11', NULL)`,
	`INSERT INTO scan_results VALUES (1, '192.168.1.10', 32400, 'http://192.168.1.10:32400/', 2, 'high', 1, 'Plex', 'Films',
		'icon', 1, 'http://192.168.1.10:32400/favicon.ico', 200, 'nginx', 'title', 'http://nas.example.lan/', 'nas.example.lan', 0, 0, 0,
		'ticked', 'My Plex', 'http://plex.example.lan/', 'Mine', 'icon', 1, '#abc', 0.5, 0.5, 0.5, 'light', '#123', 'newtab',
		'medium', 'http://plex.example.com/', 1, 5, 'Plex',
		'same', 'https://nas.example.lan/', 'http://192.168.1.10:32400/', NULL, NULL, NULL, NULL, NULL, 1, 0),
		(2, '192.168.1.11', NULL, 'http://192.168.1.11', 1, 'medium', NULL, 'Printer', NULL, NULL, NULL, NULL, NULL, NULL,
		NULL, NULL, NULL, 0, 0, 0, 'none', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL,
		NULL, NULL, 'used-by-port', 'https://printer.example.lan/', 'http://192.168.1.11', NULL, NULL, NULL, NULL, 80, 0, 1)`,
	`INSERT INTO scan_result_paths VALUES (1, 0, 'http://192.168.1.10:32400/web')`,
	`INSERT INTO scan_result_behind VALUES (1, 0, '192.168.1.10:32400')`,
	`INSERT INTO scan_result_up_codes VALUES (1, 200, 299)`,
	`INSERT INTO scan_left_out VALUES ('192.168.1.10', 8080, '/', 'status', 405, NULL, NULL, NULL),
		('192.168.1.10', 80, '', 'redirect-same-host', NULL, 'https://192.168.1.10', 443, NULL),
		('192.168.1.11', 9000, '', 'unfinished', NULL, NULL, NULL, 'too-long')`,
	`INSERT INTO scan_gateway VALUES (1, '192.168.1.1', 'router.example.lan', 'router', 'checked', NULL, 1)`,
	`INSERT INTO scan_gateway_ports VALUES (0, 80), (1, 443)`,
	`INSERT INTO scan_slow_hosts VALUES ('192.168.1.10', 'checks'), ('192.168.1.11', NULL)`,
	`INSERT INTO scan_slow_host_ports VALUES ('192.168.1.11', 9000)`,
	`INSERT INTO scan_file_entries VALUES (0, 'not-page', 'http://192.0.2.5/', 'status', 404, NULL, NULL, NULL, NULL, NULL, NULL),
		(1, 'behind', '192.168.1.10:80', NULL, NULL, NULL, NULL, NULL, 'nas.example.lan', NULL, NULL),
		(2, 'no-answer', 'http://192.168.1.12/', NULL, NULL, NULL, NULL, 'refused', NULL, NULL, 'nas2.example.lan'),
		(3, 'same-page', 'http://192.168.1.10/b', 'same-page', NULL, NULL, NULL, NULL, NULL, 'http://192.168.1.10/a', NULL),
		(4, 'not-page', 'http://192.168.1.13/', 'redirect-no-answer', NULL, '192.168.1.14', NULL, 'timeout', NULL, NULL, NULL),
		(5, 'not-page', 'http://192.168.1.15/', 'unfinished', NULL, NULL, 'closed', NULL, NULL, NULL, NULL),
		(6, 'lookup', 'http://meta.example.com/', 'name-blocked', NULL, NULL, NULL, NULL, NULL, NULL, NULL)`,
	`INSERT INTO scan_warnings VALUES (0, 'names-missing', NULL, 3, 10, NULL)`,
}

func seeded(t *testing.T) *sql.DB {
	t.Helper()
	db := created(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range fixture {
		if _, err := tx.Exec(q); err != nil {
			t.Fatalf("fixture %s: %v", q, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the fixture breaks %d foreign keys (%v)", n, err)
	}
	return db
}

func TestFixtureFillsEveryTable(t *testing.T) {
	db := seeded(t)
	for name := range wantTables {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM ` + name).Scan(&n); err != nil || n == 0 {
			t.Errorf("table %s has %d rows in the fixture (%v)", name, n, err)
		}
	}
}

// badCase is one change that must be refused by one named CHECK rule.
type badCase struct {
	rule  string // the CHECK's name: "<table>.<column>: <rule>" or "<table>: <rule>"
	table string
	where string // which row; "" = the table's first row
	set   string // the SET clause
}

// tableCases are the rules that join columns (and the column rules written as SQL of their own):
// each one broken on purpose.
var tableCases = []badCase{
	{"upgrade_changes: old_value and old_kind set together", "upgrade_changes", "", "old_kind = NULL"},
	{"upgrade_changes: old_value and old_kind set together", "upgrade_changes", "", "old_value = NULL"},
	{"upgrade_changes: new_value and new_kind set together", "upgrade_changes", "", "new_kind = NULL"},
	{"upgrade_changes: new_value and new_kind set together", "upgrade_changes", "", "new_value = NULL"},
	{"upgrade_changes: a yes/no old_value is true or false", "upgrade_changes", "seq = 1", "old_value = 'maybe'"},
	{"upgrade_changes: a yes/no new_value is true or false", "upgrade_changes", "seq = 3", "new_value = 'yes'"},
	{"upgrade_changes: a number old_value is a number", "upgrade_changes", "seq = 0", "old_value = 'abc'"},
	{"upgrade_changes: a number new_value is a number", "upgrade_changes", "seq = 0", "new_value = '1 MB'"},
	{"upgrade_changes: a picture-data old_value is a size in bytes", "upgrade_changes", "seq = 2", "old_value = '2.5'"},
	{"upgrade_changes: a picture-data new_value is a size in bytes", "upgrade_changes", "seq = 2", "new_kind = 'picture-data', new_value = 'x'"},
	{"upgrade_changes: a pair old_value is 2 numbers or -, with a comma", "upgrade_changes", "seq = 4", "old_value = '2 across, none down'"},
	{"upgrade_changes: a pair new_value is 2 numbers or -, with a comma", "upgrade_changes", "seq = 1", "new_value = '1,2,3'"},
	{"dashboards: header_left_text set exactly when header_left is own", "dashboards", "", "header_left = NULL"},
	{"dashboards: header_left_text set exactly when header_left is own", "dashboards", "", "header_left_text = NULL"},
	{"dashboards: header_title_text set exactly when header_title is own", "dashboards", "", "header_title = NULL"},
	{"dashboards: header_title_text set exactly when header_title is own", "dashboards", "", "header_title_text = NULL"},
	{"dashboards.path: one leading slash, then the rest", "dashboards", "", "path = 'home'"},
	{"dashboards.path: one leading slash, then the rest", "dashboards", "", "path = '//home'"},
	{"dashboards.path: one leading slash, then the rest", "dashboards", "", "path = '/'"},
	// The route opens an address of one part only (Task 5.A3c, owner 2026-12-20).
	{"dashboards: a path is one part, as the route opens it", "dashboards", "", "path = '/home/media'"},
	{"dashboards: a path is one part, as the route opens it", "dashboards", "", "path = '/media/'"},
	{"dashboards.status_checks_enabled: empty to follow the global setting, or 0 to turn checks off", "dashboards", "", "status_checks_enabled = 1"},
	{"tabs: icon_id set exactly when icon_choice is icon", "tabs", "", "icon_choice = 'none'"},
	{"tabs: icon_id set exactly when icon_choice is icon", "tabs", "", "icon_id = NULL"},
	// No icon keeps no icon look (Task 5.A3c, owner 2026-12-20).
	{"tabs: no icon background or icon opacity without an icon", "tabs", "", "icon_choice = 'none', icon_id = NULL"},
	{"tabs: no icon background or icon opacity without an icon", "tabs", "", "icon_choice = 'none', icon_id = NULL, icon_backing = NULL"},
	{"tabs: no icon background or icon opacity without an icon", "tabs", "", "icon_choice = NULL, icon_id = NULL"},
	{"items: no icon background or icon opacity without an icon", "items", "id = 'n1'", "icon_choice = NULL, icon_opacity = 1"},
	{"items: exactly one parent, a tab or a folder", "items", "id = 'f1'", "parent_folder_id = 'f1'"},
	{"items: exactly one parent, a tab or a folder", "items", "id = 'n1'", "parent_folder_id = NULL"},
	// The cheap half of the loop rule (Task 5.A3b, review #1): deeper loops stay with the save and Check database.
	{"items: a folder is never its own parent", "items", "id = 'f1'", "tab_id = NULL, x = NULL, y = NULL, position = 5, parent_folder_id = 'f1'"},
	{"items: x and y set exactly for an item on a tab", "items", "id = 'f1'", "x = NULL"},
	{"items: x and y set exactly for an item on a tab", "items", "id = 'n1'", "y = 0"},
	{"items: icon_id set exactly when icon_choice is icon", "items", "id = 'f1'", "icon_id = 1"},
	{"items: icon_id set exactly when icon_choice is icon", "items", "id = 'l1'", "icon_choice = NULL"},
	{"items: no icon background or icon opacity without an icon", "items", "id = 'n1'", "icon_backing = '#111'"},
	{"items: no icon background or icon opacity without an icon", "items", "id = 'n1'", "icon_opacity = 0"},
	{"folders: open_w and open_h set together", "folders", "", "open_h = NULL"},
	{"folders: max_cols and max_rows set together", "folders", "", "max_cols = 3"},
	{"folders: a tab position only on a shape with a tab", "folders", "", "shape = 'rounded'"},
	{"folders: a tab position only on a shape with a tab", "folders", "", "shape = NULL"}, // empty = Rounded
	{"link_tile_up_codes: from_code no more than to_code", "link_tile_up_codes", "", "from_code = 300"},
	{"note_tiles: a pin, its colour, metal and place, and a droop only on a pinned note", "note_tiles", "", "shape = 'plain'"},
	{"note_tiles: a pin, its colour, metal and place, and a droop only on a pinned note", "note_tiles", "", "shape = NULL"},
	{"note_tiles: a droop only with the pin at the left or right", "note_tiles", "", "pin_place = 'centre'"},
	{"note_tiles: a droop only with the pin at the left or right", "note_tiles", "", "pin_place = NULL"}, // empty = centre
	{"note_tiles: tape only on a taped note", "note_tiles", "", "tape = 'top'"},
	{"note_tiles: a tail only on a speech or thought bubble", "note_tiles", "", "tail = 'left'"},
	// An empty shape is Rounded, which has no tail (schema batch #1: the rule's IN let an empty shape through).
	{"note_tiles: a tail only on a speech or thought bubble", "note_tiles", "",
		"shape = NULL, pin = NULL, pin_colour = NULL, pin_metal = NULL, pin_place = NULL, droops = 0, tail = 'left'"},
	{"note_tiles: a fold only on a sticky note", "note_tiles", "", "fold = 'right'"},
	{"note_tiles: wide_w and wide_h set together", "note_tiles", "", "wide_h = NULL"},
	{"script_tiles.script_name: 1 to 200 characters, not only spaces, with no slash or backslash", "script_tiles", "", "script_name = ''"},
	{"script_tiles.script_name: 1 to 200 characters, not only spaces, with no slash or backslash", "script_tiles", "", "script_name = '   '"},
	{"script_tiles.script_name: 1 to 200 characters, not only spaces, with no slash or backslash", "script_tiles", "", "script_name = '" + strings.Repeat("a", 201) + "'"},
	{"script_tiles.script_name: 1 to 200 characters, not only spaces, with no slash or backslash", "script_tiles", "", "script_name = '../x.sh'"},
	{"script_tiles.script_name: 1 to 200 characters, not only spaces, with no slash or backslash", "script_tiles", "", `script_name = 'a\b.sh'`},
	{"picture_files.sha256: 64 lower-case hex digits", "picture_files", "", "sha256 = 'abc'"},
	{"picture_files.sha256: 64 lower-case hex digits", "picture_files", "", "sha256 = '" + strings.Repeat("A", 64) + "'"},
	{"picture_files.sha256: 64 lower-case hex digits", "picture_files", "", "sha256 = '" + strings.Repeat("g", 64) + "'"},
	{"icons.builtin_key: a set and a name, with no slash or backslash, e.g. mdi:home", "icons", "id = 1", "builtin_key = 'mdihome'"},
	{"icons.builtin_key: a set and a name, with no slash or backslash, e.g. mdi:home", "icons", "id = 1", "builtin_key = ':home'"},
	{"icons.builtin_key: a set and a name, with no slash or backslash, e.g. mdi:home", "icons", "id = 1", "builtin_key = 'https://host/a.png'"},
	{"icons.builtin_key: a set and a name, with no slash or backslash, e.g. mdi:home", "icons", "id = 1", `builtin_key = 'mdi:a\b'`},
	{"icons: a built-in or a picture of yours, never both or neither", "icons", "id = 1", "picture_sha256 = '" + shaB + "'"},
	{"icons: a built-in or a picture of yours, never both or neither", "icons", "id = 1", "builtin_key = NULL"},
	{"icons: yours always has a name and a category", "icons", "id = 2", "category_id = NULL"},
	{"icons: yours always has a name and a category", "icons", "id = 2", "name = NULL"},
	{"icons: a built-in has no origin; yours always has one", "icons", "id = 1", "added_by = 'upload'"},
	{"icons: a built-in has no origin; yours always has one", "icons", "id = 2", "added_by = NULL"},
	{"backgrounds.builtin_key: preset: and a name", "backgrounds", "id = 2", "builtin_key = 'sunset.jpg'"},
	{"backgrounds.builtin_key: preset: and a name", "backgrounds", "id = 2", "builtin_key = 'preset:'"},
	{"backgrounds: a built-in or a picture of yours, never both or neither", "backgrounds", "id = 1", "builtin_key = 'preset:x'"},
	{"backgrounds: yours always has a name and a category", "backgrounds", "id = 1", "name = NULL"},
	{"backgrounds: yours always has a name and a category", "backgrounds", "id = 1", "category_id = NULL"},
	{"backgrounds: a built-in has no origin; yours always has one", "backgrounds", "id = 2", "added_by = 'address'"},
	{"backgrounds: a built-in has no origin; yours always has one", "backgrounds", "id = 1", "added_by = NULL"},
	{"icon_categories: icon_id set exactly when icon_choice is icon", "icon_categories", "", "icon_id = 1"},
	{"icon_categories: yours always has a name and a place", "icon_categories", "", "position = NULL"},
	{"background_categories: icon_id set exactly when icon_choice is icon", "background_categories", "", "icon_choice = 'icon'"},
	{"background_categories: yours always has a name and a place", "background_categories", "", "name = NULL"},
	{"discovery_categories: icon_id set exactly when icon_choice is icon", "discovery_categories", "", "icon_id = 2"},
	{"discovery_categories: yours always has a name and a place", "discovery_categories", "", "builtin_key = NULL"},
	{"background_choices: exactly one of a dashboard, a tab or a folder", "background_choices", "id = 1", "dashboard_id = NULL"},
	{"background_choices: exactly one of a dashboard, a tab or a folder", "background_choices", "id = 2", "dashboard_id = 'd2'"},
	{"background_choices: colour set exactly for a colour background", "background_choices", "id = 1", "colour = '#000'"},
	{"background_choices: colour set exactly for a colour background", "background_choices", "id = 4", "colour = NULL"},
	{"background_choices: picture_id set exactly for a picture background", "background_choices", "id = 1", "picture_id = NULL"},
	{"background_choices: picture_id set exactly for a picture background", "background_choices", "id = 2", "picture_id = 1"},
	{"background_choices: no fit on a colour background", "background_choices", "id = 4", "fit = 'cover'"},
	// A folder's colour is its own Colour; the save refuses a colour background on a folder (Task 5.A2), and so does
	// the layout (Task 5.A3b, review #10).
	// Automatic text is stored empty in a result's edits, as on a tile (Task 5.A3b, layout review #12).
	{"scan_results.edit_text_colour: one of light, dark", "scan_results", "", "edit_text_colour = 'auto'"},
	{"background_choices: a folder's background is never a colour", "background_choices", "id = 3", "kind = 'colour', colour = '#000', picture_id = NULL"},
	{"background_choices: slide time and transition only on a slideshow", "background_choices", "id = 1", "slide_seconds = 5"},
	{"background_choices: slide time and transition only on a slideshow", "background_choices", "id = 1", "transition = 'zoom'"},
	{"tile_status: failing_since_at only while the check fails", "tile_status", "", "outcome = 'ok', http_code = NULL"},
	{"tile_status: an HTTP code only when the outcome is ok or code", "tile_status", "", "outcome = 'timeout'"},
	{"tile_status: an HTTP code only when the outcome is ok or code", "tile_status", "", "outcome = 'tls'"},
	// An outcome "code" is a server's answer, so its code is always there (schema batch #2).
	{"tile_status: an HTTP code always with the outcome code", "tile_status", "", "http_code = NULL"},
	// Where a redirect sent the check, kept only on a failed connection there (Task 5.A8b, W2).
	{"tile_status.sent_to: 1 to 300 characters", "tile_status", "", "outcome = 'refused', http_code = NULL, sent_to = ''"},
	{"tile_status: sent_to only on a connection that failed where a redirect sent it", "tile_status", "", "sent_to = 'http://127.0.0.1:8999'"},
	{"syslog_certificates.pem: a certificate, from -----BEGIN CERTIFICATE-----", "syslog_certificates", "", "pem = 'MIIB'"},
	{"backups.file_name: hops-backup-<time>.db.gz or .db", "backups", "", "file_name = 'x.db'"},
	{"backups.file_name: hops-backup-<time>.db.gz or .db", "backups", "", "file_name = 'hops-backup-1.zip'"},
	{"backups: upgrade_to only on a before-upgrade backup", "backups", "", "reason = 'startup'"},
	{"backups: added_at set exactly for an added backup", "backups", "", "added_at = 1"},
	{"backups: added_at set exactly for an added backup", "backups", "", "reason = 'added', upgrade_to = NULL"},
	{"backups: made_at_unknown only on an added backup", "backups", "", "made_at_unknown = 1"},
	{"backups: before_change only on a backup before a change, or one added from a file", "backups", "", "before_change = 'saving \"Home\"'"},
	{"backups.before_change: 1 to 300 characters", "backups", "", "reason = 'before-save', upgrade_to = NULL, before_change = ''"},
	{"backups: damaged_at and damage_detail set together", "backups", "", "damaged_at = 1"},
	{"backups.content_sha256: 64 lower-case hex digits", "backups", "", "content_sha256 = 'ABC'"},
	{"backup_picture_names.picture_sha256: 64 lower-case hex digits", "backup_picture_names", "", "picture_sha256 = 'ABC'"},
	{"db_health: last_full_check_at and last_full_check set together", "db_health", "", "last_full_check = NULL"},
	{"db_health: when, how and what damage was found set together", "db_health", "", "damaged_at = 1"},
	{"db_health: when, how and what damage was found set together", "db_health", "", "damaged_at = 1, damaged_found_by = 'full-check'"},
	{"notices.kind: a kind HOPS's code names, starting with a lower-case letter", "notices", "", "kind = 'Backup'"},
	{"notices.kind: a kind HOPS's code names, starting with a lower-case letter", "notices", "", "kind = ''"},
	{"notice_items.kind: a fact HOPS's code names, starting with a lower-case letter", "notice_items", "", "kind = 'Missing'"},
	{"notice_items.kind: a fact HOPS's code names, starting with a lower-case letter", "notice_items", "", "kind = ''"},
	{"version_check: failure_detail set exactly when the last try failed", "version_check", "", "last_try = 'failed'"},
	{"version_check: failure_detail set exactly when the last try failed", "version_check", "", "failure_detail = 'x'"},
	{"version_check: latest_version and latest_known_at set together", "version_check", "", "latest_known_at = NULL"},
	{"version_check: latest_version and latest_url set together", "version_check", "", "latest_url = NULL"},
	{"version_check: latest_version and latest_url set together", "version_check", "", "latest_version = NULL, latest_known_at = NULL"},
	{"helpers: last_hello_at and hello_protocol set together", "helpers", "", "hello_protocol = NULL"},
	{"helpers: last_hello_at and hello_protocol set together", "helpers", "", "last_hello_at = NULL"},
	{"helpers: a helper that said hello has connected", "helpers", "", "last_seen_at = NULL, uninstalled_at = NULL"},
	{"helpers: an uninstalled helper has connected", "helpers", "", "last_seen_at = NULL, last_hello_at = NULL, hello_protocol = NULL"},
	{"picture_removals: file_name set exactly for an import", "picture_removals", "", "event = 'upgrade'"},
	{"picture_removals: file_name set exactly for an import", "picture_removals", "", "file_name = NULL"},
	{"removed_picture_uses: at most one thing", "removed_picture_uses", "", "item_id = 'x1'"},
	{"removed_picture_uses: at most one thing", "removed_picture_uses", "", "row_table = NULL, row_id = NULL, dashboard_id = 'd1', tab_id = 't1'"},
	{"removed_picture_uses: row_table and row_id set together", "removed_picture_uses", "", "row_id = NULL"},
	{"removed_picture_uses: row_table and row_id set together", "removed_picture_uses", "", "row_table = NULL"},
	// §2.11
	{"scan: a range and an intensity exactly for a network scan, and Your domain only on one", "scan", "", "intensity = NULL"},
	{"scan: a range and an intensity exactly for a network scan, and Your domain only on one", "scan", "", "ranges = NULL"},
	{"scan: the file's facts exactly for a check of a file", "scan", "", "file_found = 1"},
	{"scan: the file's facts exactly for a check of a file", "scan", "", "file_proxy_patterns = 0"},
	{"scan: finished_at set exactly when the scan isn't running", "scan", "", "state = 'running', failure = NULL, time_limit_minutes = NULL"},
	{"scan: finished_at set exactly when the scan isn't running", "scan", "", "finished_at = NULL"},
	{"scan: failure set exactly for a failed scan", "scan", "", "state = 'complete'"},
	{"scan: failure set exactly for a failed scan", "scan", "", "failure = NULL, time_limit_minutes = NULL"},
	{"scan: time_limit_minutes set exactly for a scan that reached its time limit", "scan", "", "failure = 'shutdown'"},
	{"scan: progress_done no more than progress_total", "scan", "", "progress_done = 11"},
	{"scan_results: a page icon chosen only where the page has one", "scan_results", "id = 2", "edit_icon_choice = 'page'"},
	{"scan_results: category_gone only on a result in Other", "scan_results", "id = 1", "category_gone = 1"},
	{"detectors: a changed built-in has its name", "detectors", "id = 2", "name = NULL"},
	{"scan_results: icon_id set exactly when icon_choice is icon", "scan_results", "id = 1", "icon_id = NULL"},
	{"scan_results: edit_icon_id set exactly when edit_icon_choice is icon", "scan_results", "id = 1", "edit_icon_choice = 'none'"},
	{"scan_results: edit_icon_id set exactly when edit_icon_choice is icon", "scan_results", "id = 2", "edit_icon_id = 1"},
	{"scan_results: the tried link and the row's address link set exactly with a domain check", "scan_results", "id = 1", "domain_url = NULL"},
	{"scan_results: the tried link and the row's address link set exactly with a domain check", "scan_results", "id = 2", "domain_address_url = NULL"},
	{"scan_results: the tried link and the row's address link set exactly with a domain check", "scan_results", "id = 2", "domain_check = NULL, domain_port = NULL"},
	{"scan_results: domain_app only on a different app", "scan_results", "id = 1", "domain_app = 'Grafana'"},
	{"scan_results: domain_error_code only on a different app nothing named", "scan_results", "id = 1", "domain_error_code = 502"},
	{"scan_results: domain_error_code only on a different app nothing named", "scan_results", "id = 1",
		"domain_check = 'different', domain_app = 'Grafana', domain_error_code = 502"},
	{"scan_results: domain_why only with no answer", "scan_results", "id = 1", "domain_why = 'timeout'"},
	{"scan_results: domain_target only on a redirect", "scan_results", "id = 1", "domain_target = 'nas.example.lan'"},
	{"scan_results: domain_port set exactly for a link another port uses", "scan_results", "id = 1", "domain_port = 80"},
	{"scan_results: domain_port set exactly for a link another port uses", "scan_results", "id = 2", "domain_port = NULL"},
	{"scan_result_up_codes: from_code no more than to_code", "scan_result_up_codes", "", "from_code = 300"},
	{"scan_left_out: http_code set exactly for an answer that isn't a page", "scan_left_out", "port = 8080", "http_code = NULL"},
	{"scan_left_out: http_code set exactly for an answer that isn't a page", "scan_left_out", "port = 80", "http_code = 301"},
	{"scan_left_out: target set exactly for a redirect", "scan_left_out", "port = 80", "target = NULL"},
	{"scan_left_out: target set exactly for a redirect", "scan_left_out", "port = 8080", "target = 'x'"},
	{"scan_left_out: target_port set exactly for a redirect to the same machine", "scan_left_out", "port = 80", "target_port = NULL"},
	{"scan_left_out: target_port set exactly for a redirect to the same machine", "scan_left_out", "port = 80", "reason = 'redirect'"},
	{"scan_left_out: fetch_failure set exactly for a page that stopped or a redirect that didn't answer", "scan_left_out", "port = 9000", "fetch_failure = NULL"},
	{"scan_left_out: fetch_failure set exactly for a page that stopped or a redirect that didn't answer", "scan_left_out", "port = 8080", "fetch_failure = 'tls'"},
	{"scan_gateway: problem set exactly when the gateway wasn't found or wasn't checked", "scan_gateway", "", "problem = 'no-route'"},
	{"scan_gateway: problem set exactly when the gateway wasn't found or wasn't checked", "scan_gateway", "", "state = 'skipped'"},
	{"scan_gateway: an address wherever the state or the problem names one", "scan_gateway", "", "address = NULL"},
	{"scan_gateway: an address wherever the state or the problem names one", "scan_gateway", "", "state = 'not-found', problem = 'not-home', address = NULL"},
	{"scan_file_entries: a reason from its group's list, and none in a group without one", "scan_file_entries", "position = 0", "reason = 'too-many'"},
	{"scan_file_entries: a reason from its group's list, and none in a group without one", "scan_file_entries", "position = 0", "reason = NULL, http_code = NULL"},
	{"scan_file_entries: a reason from its group's list, and none in a group without one", "scan_file_entries", "position = 1", "reason = 'not-checked'"},
	{"scan_file_entries: http_code set exactly for an answer that isn't a page", "scan_file_entries", "position = 0", "http_code = NULL"},
	{"scan_file_entries: http_code set exactly for an answer that isn't a page", "scan_file_entries", "position = 5", "http_code = 500"},
	{"scan_file_entries: target set exactly for a redirect or a favourite that isn't a website", "scan_file_entries", "position = 4", "target = NULL"},
	{"scan_file_entries: target set exactly for a redirect or a favourite that isn't a website", "scan_file_entries", "position = 0", "target = 'x'"},
	{"scan_file_entries: fetch_failure set exactly for a page that stopped loading", "scan_file_entries", "position = 5", "fetch_failure = NULL"},
	{"scan_file_entries: fetch_failure set exactly for a page that stopped loading", "scan_file_entries", "position = 0", "fetch_failure = 'tls'"},
	{"scan_file_entries: no_answer set exactly for an address, or a redirect's page, that gave no answer", "scan_file_entries", "position = 2", "no_answer = NULL"},
	{"scan_file_entries: no_answer set exactly for an address, or a redirect's page, that gave no answer", "scan_file_entries", "position = 4", "no_answer = NULL"},
	{"scan_file_entries: no_answer set exactly for an address, or a redirect's page, that gave no answer", "scan_file_entries", "position = 5", "no_answer = 'tls'"},
	{"scan_file_entries: name set exactly for an address behind your proxy", "scan_file_entries", "position = 1", "name = NULL"},
	{"scan_file_entries: name set exactly for an address behind your proxy", "scan_file_entries", "position = 2", "name = 'x'"},
	{"scan_file_entries: link set exactly for an address that shares a result", "scan_file_entries", "position = 3", "link = NULL"},
	{"scan_file_entries: link set exactly for an address that shares a result", "scan_file_entries", "position = 0", "link = 'x'"},
	{"scan_warnings.kind: a kind HOPS's code names, starting with a lower-case letter", "scan_warnings", "", "kind = 'Names'"},
	{"scan_warnings: count no more than total", "scan_warnings", "", "count = 11"},
	{"scan_warnings.kind: a kind HOPS's code names, starting with a lower-case letter", "scan_warnings", "", "kind = ''"},
	{"detectors.builtin_key: a namespace and a name, e.g. core/plex", "detectors", "id = 1", "builtin_key = 'plex'"},
	{"detectors.builtin_key: a namespace and a name, e.g. core/plex", "detectors", "id = 1", "builtin_key = 'core/'"},
	{"detectors.based_on_fingerprint: 16 lower-case hex digits", "detectors", "id = 2", "based_on_fingerprint = 'abc'"},
	{"detectors.based_on_fingerprint: 16 lower-case hex digits", "detectors", "id = 2", "based_on_fingerprint = '0123456789ABCDEF'"},
	{"detectors: one of yours holds its own definition", "detectors", "id = 3", "changed = 0"},
	{"detectors: one of yours holds its own definition", "detectors", "id = 3", "name = NULL"},
	{"detectors: a fingerprint only on a changed built-in (empty: its origin isn't known)", "detectors", "id = 1", "based_on_fingerprint = '0123456789abcdef'"},
	{"detectors: a fingerprint only on a changed built-in (empty: its origin isn't known)", "detectors", "id = 3", "based_on_fingerprint = '0123456789abcdef'"},
	{"detectors: a built-in's definition only when it is changed", "detectors", "id = 1", "name = 'Plex'"},
	{"detectors: a built-in's definition only when it is changed", "detectors", "id = 1", "confidence = 'high'"},
	{"detectors: a definition has its confidence", "detectors", "id = 2", "confidence = NULL"},
	{"detectors: icon_id set exactly when icon_choice is icon", "detectors", "id = 2", "icon_id = NULL"},
}

// columnCases makes the bad values for a column rule of a standard kind (a choice, yes/no, a
// colour, a range…); a column rule written as SQL of its own needs its cases in tableCases.
func columnCases(table string, c Col) []badCase {
	rule := c.CheckName(table)
	one := func(v string) badCase { return badCase{rule, table, "", c.Name + " = " + v} }
	num := func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
	switch c.kind {
	case ruleChoice:
		return []badCase{one("'no-such-choice'"), one("''")}
	case ruleYesNo:
		return []badCase{one("2"), one("-1")}
	case ruleColour:
		return []badCase{one("'red'"), one("'#ABC'"), one("'#abcd'"), one("'abc'")}
	case ruleRange:
		step := 1.0
		if strings.HasPrefix(c.Decl, "REAL") {
			step = 0.01
		}
		return []badCase{one(num(c.lo - step)), one(num(c.hi + step))}
	case ruleAtLeast:
		return []badCase{one(num(c.lo - 1))}
	case ruleLength:
		return []badCase{one("'" + strings.Repeat("a", int(c.lo)-1) + "'"), one("'" + strings.Repeat("a", int(c.hi)+1) + "'")}
	case ruleNotEmpty:
		return []badCase{one("''")}
	case ruleNotBlank:
		return []badCase{one("''"), one("'   '")}
	case ruleOneRow:
		return []badCase{one("2")}
	}
	return nil
}

func TestEveryCheckRefusesItsBadValue(t *testing.T) {
	tables, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	db := seeded(t)
	cases := append([]badCase(nil), tableCases...)
	names := map[string]bool{}
	for _, tb := range tables {
		for _, c := range tb.Cols {
			if c.Expr == "" {
				continue
			}
			n := c.CheckName(tb.Name)
			if names[n] {
				t.Errorf("two rules share the name %q", n)
			}
			names[n] = true
			cases = append(cases, columnCases(tb.Name, c)...)
		}
		for _, k := range tb.Checks {
			n := k.Name(tb.Name)
			if names[n] {
				t.Errorf("two rules share the name %q", n)
			}
			names[n] = true
		}
	}
	tried := map[string]int{}
	for _, bc := range cases {
		if !names[bc.rule] {
			t.Errorf("a case names a rule the schema doesn't have: %q", bc.rule)
			continue
		}
		tried[bc.rule]++
		err := inRolledBack(t, db, func(tx *sql.Tx) error {
			where := bc.where
			if where == "" {
				where = "rowid = (SELECT min(rowid) FROM " + bc.table + ")"
			}
			res, err := tx.Exec("UPDATE " + bc.table + " SET " + bc.set + " WHERE " + where)
			if err == nil {
				if n, _ := res.RowsAffected(); n != 1 {
					return fmt.Errorf("the case changed %d rows, not 1", n)
				}
			}
			return err
		})
		want := "CHECK constraint failed: " + bc.rule
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s SET %s: got %v\n    want a refusal naming %q", bc.table, bc.set, err, bc.rule)
		}
	}
	for n := range names {
		if tried[n] == 0 {
			t.Errorf("no case breaks the rule %q", n)
		}
	}
	// Every CHECK of design §2 for these tables. A rule dropped from the schema would take its own
	// generated cases with it, so the number is pinned: a change here is a change to the design.
	// 368: phase 1.8 added "a helper that said hello has connected" (owner, 2026-11-28: "Keep "last seen"");
	// 373: and the five shortened flags, each 0 or 1 (controller, 2026-11-28, review 1 finding 1);
	// 377: icons and backgrounds each gained added_by and its rule with builtin_key (owner, 2026-11-29: "it
	// will if we tag it if it is uploaded or discovered"; design §2.4);
	// 387: upgrade_changes, the listing's lines as typed facts (phase 2.4, controller's ruling NC1, 2026-11-29):
	// seq, kind, place_kind, place_part, reason, old_kind, new_kind, count and the two value-with-kind rules;
	// 396: and shortened, and each value kind held to its form (review 1, #8), four for each of old_ and new_;
	// 397: shows_now, what shows in place of a removed picture (batch-2 review, W4);
	// 399: the header's left side choice and its rule with the left text (owner, 2026-11-30: "Keep it");
	// 401: an added backup whose made-at time isn't known, 0 or 1, and only on an added backup (R3.6a review, S7);
	// 402: a backup's content print, 64 lower-case hex digits (owner checkpoint 2026-12-05: no duplicate backups);
	// 405: upgrade_change_moved's position, x and y, each at least 0 (Task R3.6b: what a folder made bigger moved);
	// 407: backup_picture_names' path not blank and picture_sha256 a fingerprint (Task R3.6b fix round, S9).
	// 408: notice_items.kind, a fact HOPS's code names (Task R3.6c, batch-2 review C7);
	// 409: upgrade_change_moved.kind, what a folder made bigger moved, named by its kind (Task R3.6c, review L9);
	// 408: scan's "failure_detail only with a failure" went with the column (Task R3.6c fix round 28: nothing read it).
	// 411: removed_picture_uses' row_table choice, "at most one thing" and "row_table and row_id set together" (owner
	// 2026-12-10: Removed pictures keeps Locate).
	// 412: tile_status, "an HTTP code always with the outcome code" (Task R3.7s, schema batch #2).
	// 413: tabs.id, 1 to 100 characters, as dashboards' and items' ids (schema batch #5a).
	// 414: dashboards.header_title_text not empty, as header_left_text (schema batch #5c).
	// 416: scan_results.domain_error_code, 400 to 999, and only on a different app nothing named (owner,
	// 2026-12-11, Task R3.7a: "a different app (an error page, code 502)").
	// 414: scan's private_entries_left_out went, its "0 or 1" and "only of a check of a file" with it (Task R3.7c c4,
	// E2: a backup keeps a file check whole).
	// 415: scan_results.internet, 0 or 1 (Task R3.7c review S1: an internet site's icon is fetched only from the internet).
	// 416: scan_results.cert_not_valid, 0 or 1 (Task R3.7c review N1: an internet site whose certificate isn't valid).
	// 415: scan_result_paths.checked's 0 or 1 went (Task R3.7c d1, owner 2026-12-13: a row's other addresses are
	// only a path word's finds, each checked).
	// 414: scan's file_proxy_local and its "at least 0" went (Task R3.7c d3b: one line counts the names checked by
	// their names only, file_proxy_no_address).
	// 415: scan_warnings' count no more than its total, as scan's progress is (DDL review 2, #7).
	// 417: items, "a folder is never its own parent", and background_choices, "a folder's background is never a
	// colour" (Task 5.A3b, layout review #1 and #10).
	// 418: dashboards, "a path is one part, as the route opens it" (Task 5.A3c, owner 2026-12-20).
	// 420: tabs and items, "no icon background or icon opacity without an icon" (Task 5.A3c, owner 2026-12-20).
	// 418: icons' colour gone, with its two rules (the column's and "a colour only on a built-in"; Task 5.A3c, owner
	// 2026-12-20).
	// 419: host_names' length, Other names for HOPS (Task 5.A5c, owner 2026-12-20).
	// 421: backups.before_change, its length and "only on a backup before a change, or one added from a file" (Task
	// 5.A8b, owner 2026-12-22: "yes to backup labels").
	// 423: tile_status.sent_to, its length and "only on a connection that failed where a redirect sent it" (Task
	// 5.A8b, W2).
	// 424: helpers, "an uninstalled helper has connected" (Task 5.B1b, W3).
	if len(names) != 424 {
		t.Errorf("the schema has %d named rules, the design 424", len(names))
	}
	t.Logf("%d rules, %d bad values refused", len(names), len(cases))
}

// Every value of every choice list is accepted by its own rule (a list typed wrong refuses a good value).
func TestEveryChoiceAcceptsItsWholeList(t *testing.T) {
	tables, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	db := seeded(t)
	n := 0
	for _, tb := range tables {
		for _, c := range tb.Cols {
			if c.kind != ruleChoice {
				continue
			}
			for _, v := range c.Choices {
				n++
				err := inRolledBack(t, db, func(tx *sql.Tx) error {
					_, err := tx.Exec("UPDATE "+tb.Name+" SET "+c.Name+" = ? WHERE rowid = (SELECT min(rowid) FROM "+tb.Name+")", v)
					return err
				})
				if err != nil && strings.Contains(err.Error(), c.CheckName(tb.Name)) {
					t.Errorf("%s.%s refuses %q from its own list: %v", tb.Name, c.Name, v, err)
				}
			}
		}
	}
	if n < 100 {
		t.Errorf("only %d choice values tried; the lists look empty", n)
	}
}

func inRolledBack(t *testing.T, db *sql.DB, f func(*sql.Tx) error) error {
	t.Helper()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	return f(tx)
}

// fkCase deletes a parent row and says what must happen to the child.
type fkCase struct {
	child, cols, parent string // the foreign key: child(cols) → parent
	setup               []string
	del                 string // the DELETE of the parent
	restrict            bool   // true: the delete is refused; false: the child row goes with it
	childLeft           string // a count of the child rows that must be 0 (cascade) or stay above 0 (restrict)
}

var fkCases = []fkCase{
	{"tabs", "dashboard_id", "dashboards", nil, `DELETE FROM dashboards WHERE id = 'd1'`, false, `SELECT count(*) FROM tabs WHERE id = 't1'`},
	{"tabs", "icon_id", "icons", nil, `DELETE FROM icons WHERE id = 1`, true, `SELECT count(*) FROM tabs WHERE icon_id = 1`},
	{"items", "tab_id", "tabs", nil, `DELETE FROM tabs WHERE id = 't1'`, false, `SELECT count(*) FROM items`},
	{"items", "parent_folder_id", "folders", nil, `DELETE FROM folders WHERE item_id = 'f1'`, false, `SELECT count(*) FROM items WHERE id = 'n1'`},
	{"items", "icon_id", "icons", nil, `DELETE FROM icons WHERE id = 2`, true, `SELECT count(*) FROM items WHERE icon_id = 2`},
	{"folders", "item_id, kind", "items", nil, `DELETE FROM items WHERE id = 'f1'`, false, `SELECT count(*) FROM folders`},
	{"link_tiles", "item_id, kind", "items", nil, `DELETE FROM items WHERE id = 'l1'`, false, `SELECT count(*) FROM link_tiles`},
	{"link_tile_up_codes", "item_id", "link_tiles", nil, `DELETE FROM link_tiles WHERE item_id = 'l1'`, false, `SELECT count(*) FROM link_tile_up_codes`},
	{"note_tiles", "item_id, kind", "items", nil, `DELETE FROM items WHERE id = 'n1'`, false, `SELECT count(*) FROM note_tiles`},
	{"script_tiles", "item_id, kind", "items", nil, `DELETE FROM items WHERE id = 's1'`, false, `SELECT count(*) FROM script_tiles`},
	{"script_tiles", "helper_id", "helpers", nil, `DELETE FROM helpers WHERE id = 'h1'`, true, `SELECT count(*) FROM script_tiles`},
	{"icons", "picture_sha256", "picture_files", []string{`DELETE FROM backup_set_pictures`}, `DELETE FROM picture_files WHERE sha256 = '` + shaA + `'`, true, `SELECT count(*) FROM icons WHERE id = 2`},
	{"icons", "category_id", "icon_categories", nil, `DELETE FROM icon_categories WHERE id = 1`, true, `SELECT count(*) FROM icons WHERE id = 2`},
	{"backgrounds", "picture_sha256", "picture_files", nil, `DELETE FROM picture_files WHERE sha256 = '` + shaB + `'`, true, `SELECT count(*) FROM backgrounds WHERE id = 1`},
	{"backgrounds", "category_id", "background_categories", nil, `DELETE FROM background_categories WHERE id = 1`, true, `SELECT count(*) FROM backgrounds WHERE id = 1`},
	{"icon_categories", "icon_id", "icons", []string{`INSERT INTO icons VALUES (9, 'mdi:star', NULL, NULL, NULL, NULL, 1)`, `UPDATE icon_categories SET icon_choice = 'icon', icon_id = 9`},
		`DELETE FROM icons WHERE id = 9`, true, `SELECT count(*) FROM icon_categories WHERE icon_id = 9`},
	{"background_categories", "icon_id", "icons", []string{`INSERT INTO icons VALUES (9, 'mdi:star', NULL, NULL, NULL, NULL, 1)`, `UPDATE background_categories SET icon_choice = 'icon', icon_id = 9`},
		`DELETE FROM icons WHERE id = 9`, true, `SELECT count(*) FROM background_categories WHERE icon_id = 9`},
	{"discovery_categories", "icon_id", "icons", []string{`INSERT INTO icons VALUES (9, 'mdi:star', NULL, NULL, NULL, NULL, 1)`, `UPDATE discovery_categories SET icon_choice = 'icon', icon_id = 9`},
		`DELETE FROM icons WHERE id = 9`, true, `SELECT count(*) FROM discovery_categories WHERE icon_id = 9`},
	{"background_choices", "dashboard_id", "dashboards", nil, `DELETE FROM dashboards WHERE id = 'd1'`, false, `SELECT count(*) FROM background_choices WHERE id = 1`},
	{"background_choices", "tab_id", "tabs", nil, `DELETE FROM tabs WHERE id = 't1'`, false, `SELECT count(*) FROM background_choices WHERE id = 2`},
	{"background_choices", "folder_id", "folders", nil, `DELETE FROM folders WHERE item_id = 'f1'`, false, `SELECT count(*) FROM background_choices WHERE id = 3`},
	{"background_choices", "picture_id", "backgrounds", []string{`DELETE FROM slideshow_pictures`}, `DELETE FROM backgrounds WHERE id = 1`, true, `SELECT count(*) FROM background_choices WHERE picture_id = 1`},
	{"slideshow_pictures", "choice_id", "background_choices", nil, `DELETE FROM background_choices WHERE id = 2`, false, `SELECT count(*) FROM slideshow_pictures`},
	{"slideshow_pictures", "picture_id", "backgrounds", []string{`INSERT INTO backgrounds VALUES (9, 'preset:switch-panel.jpg', NULL, NULL, NULL, NULL, 1)`, `UPDATE slideshow_pictures SET picture_id = 9`},
		`DELETE FROM backgrounds WHERE id = 9`, true, `SELECT count(*) FROM slideshow_pictures WHERE picture_id = 9`},
	{"tile_status", "item_id", "link_tiles", nil, `DELETE FROM link_tiles WHERE item_id = 'l1'`, false, `SELECT count(*) FROM tile_status`},
	{"backups", "picture_set_id", "backup_picture_sets", nil, `DELETE FROM backup_picture_sets WHERE id = 1`, true, `SELECT count(*) FROM backups`},
	{"backup_set_pictures", "set_id", "backup_picture_sets", []string{`DELETE FROM backups`}, `DELETE FROM backup_picture_sets WHERE id = 1`, false, `SELECT count(*) FROM backup_set_pictures`},
	{"backup_picture_names", "backup_id", "backups", nil, `DELETE FROM backups WHERE id = 1`, false, `SELECT count(*) FROM backup_picture_names`},
	{"backup_set_pictures", "picture_sha256", "picture_files", []string{`UPDATE items SET icon_choice = NULL, icon_id = NULL WHERE id = 'l1'`, `DELETE FROM icons WHERE id = 2`}, `DELETE FROM picture_files WHERE sha256 = '` + shaA + `'`, true, `SELECT count(*) FROM backup_set_pictures`},
	{"notice_items", "notice_id", "notices", nil, `DELETE FROM notices WHERE id = 1`, false, `SELECT count(*) FROM notice_items`},
	{"upgrade_changes", "notice_id", "notices", nil, `DELETE FROM notices WHERE id = 1`, false, `SELECT count(*) FROM upgrade_changes`},
	{"upgrade_change_moved", "notice_id, seq", "upgrade_changes", nil, `DELETE FROM upgrade_changes WHERE notice_id = 1 AND seq = 0`, false, `SELECT count(*) FROM upgrade_change_moved`},
	{"helper_move_keys", "helper_id", "helpers", []string{`DELETE FROM items WHERE id = 's1'`}, `DELETE FROM helpers WHERE id = 'h1'`, false, `SELECT count(*) FROM helper_move_keys`},
	{"removed_pictures", "removal_id", "picture_removals", nil, `DELETE FROM picture_removals WHERE id = 1`, false, `SELECT count(*) FROM removed_pictures`},
	{"removed_picture_uses", "removal_id, position", "removed_pictures", nil, `DELETE FROM removed_pictures WHERE removal_id = 1`, false, `SELECT count(*) FROM removed_picture_uses`},
	// §2.11
	{"scan_results", "host", "scan_hosts", nil, `DELETE FROM scan_hosts WHERE address = '192.168.1.11'`, false, `SELECT count(*) FROM scan_results WHERE host = '192.168.1.11'`},
	{"scan_results", "detector_id", "detectors", nil, `DELETE FROM detectors WHERE id = 2`, true, `SELECT count(*) FROM scan_results WHERE detector_id = 2`},
	{"scan_results", "category_id", "discovery_categories", []string{`UPDATE detectors SET category_id = NULL`}, `DELETE FROM discovery_categories WHERE id = 1`, true, `SELECT count(*) FROM scan_results WHERE category_id = 1`},
	{"scan_results", "icon_id", "icons", []string{`UPDATE tabs SET icon_choice = NULL, icon_id = NULL, icon_backing = NULL, icon_opacity = NULL`, `UPDATE detectors SET icon_choice = NULL, icon_id = NULL`, `UPDATE scan_results SET edit_icon_choice = NULL, edit_icon_id = NULL`},
		`DELETE FROM icons WHERE id = 1`, true, `SELECT count(*) FROM scan_results WHERE icon_id = 1`},
	{"scan_results", "edit_icon_id", "icons", []string{`UPDATE tabs SET icon_choice = NULL, icon_id = NULL, icon_backing = NULL, icon_opacity = NULL`, `UPDATE detectors SET icon_choice = NULL, icon_id = NULL`, `UPDATE scan_results SET icon_choice = NULL, icon_id = NULL`},
		`DELETE FROM icons WHERE id = 1`, true, `SELECT count(*) FROM scan_results WHERE edit_icon_id = 1`},
	{"scan_result_paths", "result_id", "scan_results", nil, `DELETE FROM scan_results WHERE id = 1`, false, `SELECT count(*) FROM scan_result_paths`},
	{"scan_result_behind", "result_id", "scan_results", nil, `DELETE FROM scan_results WHERE id = 1`, false, `SELECT count(*) FROM scan_result_behind`},
	{"scan_result_up_codes", "result_id", "scan_results", nil, `DELETE FROM scan_results WHERE id = 1`, false, `SELECT count(*) FROM scan_result_up_codes`},
	{"scan_left_out", "host", "scan_hosts", nil, `DELETE FROM scan_hosts WHERE address = '192.168.1.11'`, false, `SELECT count(*) FROM scan_left_out WHERE host = '192.168.1.11'`},
	{"scan_slow_hosts", "host", "scan_hosts", nil, `DELETE FROM scan_hosts WHERE address = '192.168.1.11'`, false, `SELECT count(*) FROM scan_slow_hosts WHERE host = '192.168.1.11'`},
	{"scan_slow_host_ports", "host", "scan_slow_hosts", nil, `DELETE FROM scan_slow_hosts WHERE host = '192.168.1.11'`, false, `SELECT count(*) FROM scan_slow_host_ports`},
	{"detectors", "icon_id", "icons", []string{`UPDATE tabs SET icon_choice = NULL, icon_id = NULL, icon_backing = NULL, icon_opacity = NULL`, `UPDATE scan_results SET icon_choice = NULL, icon_id = NULL, edit_icon_choice = NULL, edit_icon_id = NULL`},
		`DELETE FROM icons WHERE id = 1`, true, `SELECT count(*) FROM detectors WHERE icon_id = 1`},
	{"detectors", "category_id", "discovery_categories", []string{`UPDATE scan_results SET category_id = NULL`}, `DELETE FROM discovery_categories WHERE id = 1`, true, `SELECT count(*) FROM detectors WHERE category_id = 1`},
	{"detector_ports", "detector_id", "detectors", nil, `DELETE FROM detectors WHERE id = 3`, false, `SELECT count(*) FROM detector_ports WHERE detector_id = 3`},
	{"detector_rules", "detector_id", "detectors", nil, `DELETE FROM detectors WHERE id = 3`, false, `SELECT count(*) FROM detector_rules WHERE detector_id = 3`},
}

func TestEveryForeignKeyDeletesAsDesigned(t *testing.T) {
	db := seeded(t)
	// Every foreign key in the database, with its ON DELETE, must have its case here.
	type key struct{ child, cols, parent, onDelete string }
	have := map[string]key{}
	for name := range wantTables {
		rows, err := db.Query(`SELECT id, "from", "table", on_delete FROM pragma_foreign_key_list(?) ORDER BY id, seq`, name)
		if err != nil {
			t.Fatal(err)
		}
		byID := map[int]*key{}
		var order []int
		for rows.Next() {
			var id int
			var from, parent, onDel string
			if err := rows.Scan(&id, &from, &parent, &onDel); err != nil {
				t.Fatal(err)
			}
			if k, ok := byID[id]; ok {
				k.cols += ", " + from
				continue
			}
			byID[id] = &key{name, from, parent, onDel}
			order = append(order, id)
		}
		_ = rows.Close()
		for _, id := range order {
			k := byID[id]
			have[k.child+"("+k.cols+")"] = *k
		}
	}
	tested := map[string]bool{}
	for _, c := range fkCases {
		id := c.child + "(" + c.cols + ")"
		k, ok := have[id]
		switch {
		case !ok:
			t.Errorf("a case names a foreign key the schema doesn't have: %s → %s", id, c.parent)
			continue
		case k.parent != c.parent:
			t.Errorf("%s points at %s, the case says %s", id, k.parent, c.parent)
		case c.restrict && k.onDelete != "RESTRICT", !c.restrict && k.onDelete != "CASCADE":
			t.Errorf("%s → %s is ON DELETE %s; the case expects restrict=%v", id, k.parent, k.onDelete, c.restrict)
		}
		tested[id] = true
		err := inRolledBack(t, db, func(tx *sql.Tx) error {
			for _, q := range c.setup {
				if _, err := tx.Exec(q); err != nil {
					t.Fatalf("%s setup %s: %v", id, q, err)
				}
			}
			var before int
			if err := tx.QueryRow(c.childLeft).Scan(&before); err != nil || before == 0 {
				t.Fatalf("%s: no child row to test with (%d, %v)", id, before, err)
			}
			_, delErr := tx.Exec(c.del)
			var after int
			if err := tx.QueryRow(c.childLeft).Scan(&after); err != nil {
				t.Fatal(err)
			}
			switch {
			case c.restrict && delErr == nil:
				return fmt.Errorf("the delete went through")
			case c.restrict && !strings.Contains(delErr.Error(), "FOREIGN KEY constraint failed"):
				return fmt.Errorf("refused, but not by the key: %v", delErr)
			case c.restrict && after != before:
				return fmt.Errorf("refused, yet the child rows went from %d to %d", before, after)
			case !c.restrict && delErr != nil:
				return fmt.Errorf("the delete was refused: %v", delErr)
			case !c.restrict && after != 0:
				return fmt.Errorf("%d child rows stayed behind", after)
			}
			return nil
		})
		if err != nil {
			t.Errorf("%s → %s: %v", id, c.parent, err)
		}
	}
	for id, k := range have {
		if !tested[id] {
			t.Errorf("no case deletes the parent of %s → %s (ON DELETE %s)", id, k.parent, k.onDelete)
		}
	}
	// 47: upgrade_changes → notices (phase 2.4, controller's ruling NC1); 48: upgrade_change_moved →
	// upgrade_changes (Task R3.6b); 49: backup_picture_names → backups (Task R3.6b fix round, S9); 50: a backup's
	// pictures as a shared set (Task 5.A7b: backup_pictures' two keys became backup_set_pictures' two and backups'
	// picture_set_id).
	if len(have) != 50 {
		t.Errorf("the design's foreign keys (phases 1.1, 1.7 and 2.4, R3.6b and 5.A7b) are 50; the schema has %d", len(have))
	}
}

// The owner's rule is "an HTTP code only with 'ok' or 'code'": a code with an ok outcome (and no
// failing time) is accepted, so a rule narrowed to 'code' alone fails here.
func TestTileStatusTakesAnHTTPCodeWithAnOKOutcome(t *testing.T) {
	db := seeded(t)
	err := inRolledBack(t, db, func(tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE tile_status SET outcome = 'ok', failing_since_at = NULL WHERE item_id = 'l1' AND http_code = 503`)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("the case changed %d rows, not 1", n)
		}
		return nil
	})
	if err != nil {
		t.Errorf("an ok outcome with its HTTP code is refused: %v", err)
	}
}

// A server may answer with any three digits (Go's client takes 600 to 999 too, and the scan tables keep them), so a
// check's write of what a server sent is never refused for its code (schema batch #2: 100 to 999, a code received).
func TestTileStatusTakesAnyThreeDigitCode(t *testing.T) {
	db := seeded(t)
	for _, code := range []int{100, 599, 600, 999} {
		err := inRolledBack(t, db, func(tx *sql.Tx) error {
			_, err := tx.Exec(`UPDATE tile_status SET outcome = 'code', http_code = ? WHERE item_id = 'l1'`, code)
			return err
		})
		if err != nil {
			t.Errorf("a code %d the server sent is refused: %v", code, err)
		}
	}
}

// A tab's id is held as a tile's or a folder's is (one id space per dashboard, the save's check refuses an empty id
// or one over 100 characters for all three): the database refuses both for a tab too (schema batch #5a).
func TestTabIDIsHeldLikeAnItemID(t *testing.T) {
	db := seeded(t)
	for _, id := range []string{"", strings.Repeat("t", 101)} {
		err := inRolledBack(t, db, func(tx *sql.Tx) error {
			_, err := tx.Exec(`INSERT INTO tabs (id, dashboard_id, position, name) VALUES (?, 'd2', 0, 'Two')`, id)
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "CHECK constraint failed: tabs.id: 1 to 100 characters") {
			t.Errorf("a tab id of %d characters: got %v, want the tabs.id rule's refusal", len(id), err)
		}
	}
}

// A scan warning's count and total are at least 1, as a notice's count is: none is stored as empty, never 0
// (nullCount), so a 0 is never a second form of "none" (schema batch #8).
func TestScanWarningCountsAreAtLeastOne(t *testing.T) {
	db := seeded(t)
	for _, col := range []string{"count", "total"} {
		err := inRolledBack(t, db, func(tx *sql.Tx) error {
			_, err := tx.Exec(`UPDATE scan_warnings SET ` + col + ` = 0`)
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "CHECK constraint failed: scan_warnings."+col+": at least 1") {
			t.Errorf("a warning's %s of 0: got %v, want its at-least-1 rule's refusal", col, err)
		}
	}
}

// A tile's own status-check wait goes up to 120 seconds, as the dashboard's and the global setting do (owner,
// 2026-12-10: "yes"); the database, the save's check and a found row's edit all take 120 and refuse 121
// (schema batch #7).
func TestTileCheckWaitGoesTo120Seconds(t *testing.T) {
	db := seeded(t)
	for _, q := range []string{`UPDATE link_tiles SET check_timeout_seconds = ?`, `UPDATE scan_results SET edit_check_timeout_seconds = ? WHERE id = 1`} {
		err := inRolledBack(t, db, func(tx *sql.Tx) error { _, err := tx.Exec(q, 120); return err })
		if err != nil {
			t.Errorf("%s with 120: %v", q, err)
		}
	}
	d := sample()
	d.Tabs[0].Items[0].Link.TimeoutSeconds = iptr(120)
	if err := CheckDashboard(d); err != nil {
		t.Errorf("a tile waiting 120 seconds is refused: %v", err)
	}
	if err := editsRefused(Edits{CheckTimeoutSeconds: 120}); err != nil {
		t.Errorf("a found row's wait of 120 seconds is refused: %v", err)
	}
	refusedWith(t, editsRefused(Edits{CheckTimeoutSeconds: 121}), "its check's wait must be from 1 second to 2 minutes")
	refusedWith(t, editsRefused(Edits{Opacity: f64(1.5)}), "its opacity must be from 0% to 100%")
}

// A number out of range says the range only where the screen shows that number; a grid place, a size in grid units,
// a place in a list or an inner value is refused without its numbers, and says what to do (review 3.7b re-check R3).
func TestColRefusalNamesARangeOnlyWhereTheScreenShowsTheNumber(t *testing.T) {
	again := "; reload the page and make the change again"
	for _, tc := range []struct {
		table, column string
		value         any
		want          string
	}{
		{"items", "x", iptr(99), "its place across the tab isn't one HOPS can use" + again},
		{"items", "y", iptr(-1), "its place down the tab isn't one HOPS can use" + again},
		{"folders", "open_w", iptr(49), "its open width isn't one HOPS can use" + again},
		{"note_tiles", "wide_w", iptr(49), "its width isn't one HOPS can use" + again},
		{"slideshow_pictures", "position", iptr(200), "its place in its list isn't one HOPS can use" + again},
		{"items", "id", strings.Repeat("x", 101), "one of its values isn't one HOPS can use" + again},
		// The screen shows these numbers, so the refusal says the range.
		{"items", "opacity", f64(2), "its opacity must be from 0% to 100%"},
		{"link_tiles", "check_timeout_seconds", iptr(121), "its check's wait must be from 1 second to 2 minutes"},
		{"background_choices", "overlay_blur", iptr(21), "its overlay's blur must be from 0 to 20"},
		{"background_choices", "slide_seconds", iptr(0), "its time per background must be at least 1 second"},
		{"folders", "max_cols", iptr(13), "its most tiles across a page must be from 1 to 12"},
		{"script_tiles", "stop_after_minutes", iptr(0), "its stop-after time must be from 1 minute to 7 days"},
	} {
		got, _ := colRefusal(tc.table, tc.column, tc.value)
		if got != tc.want {
			t.Errorf("%s.%s = %v: got %q, want %q", tc.table, tc.column, tc.value, got, tc.want)
		}
	}
}
