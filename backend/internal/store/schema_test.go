package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// openTest opens a new, empty database file with foreign keys on for every connection, as HOPS
// keeps them (database/database.go).
func openTest(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "store.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1) // one connection, as HOPS keeps it (sqlitefile.Open), so a test can't pass on a second
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// created is a new database with the whole schema.
func created(t *testing.T) *sql.DB {
	t.Helper()
	db := openTest(t)
	if err := Create(context.Background(), db); err != nil {
		t.Fatalf("Create: %v", err)
	}
	return db
}

// wantTables is design §2 (rework-design-2026-11-28), typed out by hand from the design, not from
// the code, so a column the code gets wrong (missing, extra, misnamed, wrong type or order) fails.
// Discovery's scan tables and the detectors came in phase 1.7 (owner, 2026-11-28: "Discovery tables move to
// phase 1.7"; "Yes, with the scan tables in 1.7").
// Fix round 28 (owner "ok", 2026-12-08: no dead fields): no column keeps an error's raw words that nothing reads
// (tile_status.error_detail, removed_pictures.detail and scan.failure_detail went); the cause is written to HOPS's log
// when it happens.
var wantTables = map[string]string{
	// §2.1
	"dashboards": "id TEXT, name TEXT, path TEXT, position INTEGER, revision INTEGER, admin_only INTEGER, " +
		"new_item_size TEXT, header_left TEXT, header_left_text TEXT, header_title TEXT, header_title_text TEXT, " +
		"status_checks_enabled INTEGER, status_interval_minutes INTEGER, status_timeout_seconds INTEGER, " +
		"edit_idle_minutes INTEGER, animated_folder_backgrounds INTEGER",
	// §2.2
	"tabs": "id TEXT, dashboard_id TEXT, position INTEGER, name TEXT, icon_choice TEXT, icon_id INTEGER, " +
		"icon_backing TEXT, colour TEXT, opacity REAL, text_opacity REAL, icon_opacity REAL, text_colour TEXT, " +
		"stops_status_checks INTEGER",
	// §2.3
	"items": "id TEXT, kind TEXT, tab_id TEXT, parent_folder_id TEXT, position INTEGER, x INTEGER, y INTEGER, " +
		"size TEXT, name TEXT, description TEXT, icon_choice TEXT, icon_id INTEGER, icon_backing TEXT, " +
		"colour TEXT, opacity REAL, text_opacity REAL, icon_opacity REAL, text_colour TEXT",
	"folders": "item_id TEXT, kind TEXT, open INTEGER, open_w INTEGER, open_h INTEGER, content_size TEXT, " +
		"item_sizing TEXT, max_cols INTEGER, max_rows INTEGER, shape TEXT, tab_position TEXT, " +
		"minimised_icon TEXT, show_title INTEGER, stops_status_checks INTEGER",
	"link_tiles": "item_id TEXT, kind TEXT, url TEXT, away_url TEXT, open_mode TEXT, status_check INTEGER, " +
		"check_timeout_seconds INTEGER, check_must_contain TEXT",
	"link_tile_up_codes": "item_id TEXT, from_code INTEGER, to_code INTEGER",
	"note_tiles": "item_id TEXT, kind TEXT, shape TEXT, pin TEXT, pin_colour TEXT, pin_metal TEXT, pin_place TEXT, " +
		"droops INTEGER, tape TEXT, tail TEXT, fold TEXT, wide_w INTEGER, wide_h INTEGER",
	"script_tiles": "item_id TEXT, kind TEXT, helper_id TEXT, script_name TEXT, show_output INTEGER, " +
		"when_clicked TEXT, stop_after_minutes INTEGER, signed_in_only INTEGER",
	// §2.4
	"picture_files": "sha256 TEXT, media_type TEXT, bytes INTEGER, added_at INTEGER",
	"icons": "id INTEGER, builtin_key TEXT, picture_sha256 TEXT, name TEXT, category_id INTEGER, " +
		"added_by TEXT, added_at INTEGER", // colour gone (Task 5.A3c, owner 2026-12-20)
	"backgrounds": "id INTEGER, builtin_key TEXT, picture_sha256 TEXT, name TEXT, category_id INTEGER, " +
		"added_by TEXT, added_at INTEGER",
	"icon_categories":       categoryColumns,
	"background_categories": categoryColumns,
	"discovery_categories":  categoryColumns,
	// §2.5
	"background_choices": "id INTEGER, dashboard_id TEXT, tab_id TEXT, folder_id TEXT, kind TEXT, colour TEXT, " +
		"picture_id INTEGER, opacity REAL, fit TEXT, overlay_opacity REAL, overlay_blur INTEGER, " +
		"slide_seconds INTEGER, transition TEXT, transition_seconds REAL",
	"slideshow_pictures": "choice_id INTEGER, position INTEGER, picture_id INTEGER",
	// §2.6
	"tile_status": "item_id TEXT, checked_at INTEGER, response_ms INTEGER, outcome TEXT, " +
		"http_code INTEGER, failing_since_at INTEGER, sent_to TEXT",
	// §2.7
	"settings": "id INTEGER, server_port INTEGER, server_listen TEXT, log_level TEXT, " +
		"login_rate_limit_per_min INTEGER, session_lifetime_hours INTEGER, session_idle_hours INTEGER, " +
		"edit_idle_minutes INTEGER, status_checks_enabled INTEGER, status_interval_minutes INTEGER, " +
		"status_timeout_seconds INTEGER, status_dead_after_hours INTEGER, upload_max_import_bytes INTEGER, " +
		"upload_max_background_bytes INTEGER, upload_max_icon_bytes INTEGER, upload_max_backup_bytes INTEGER, " +
		"backup_count INTEGER, http_read_header_timeout_seconds INTEGER, http_read_timeout_seconds INTEGER, " +
		"http_write_timeout_seconds INTEGER, http_idle_timeout_seconds INTEGER, " +
		"discovery_max_parallel_probes INTEGER, discovery_per_host_timeout_seconds INTEGER, " +
		"discovery_max_scan_minutes INTEGER, discovery_domain TEXT, animated_folder_backgrounds INTEGER, " +
		"animations TEXT, signed_out_buttons INTEGER, sticky_bars INTEGER, date_style TEXT, time_zone TEXT, " +
		"syslog_server TEXT, syslog_port INTEGER, syslog_protocol TEXT, syslog_min_level TEXT, " +
		"helpers_address TEXT",
	"trusted_proxies":     "cidr TEXT",
	"host_names":          "name TEXT", // Other names for HOPS (Task 5.A5c, owner 2026-12-20)
	"syslog_certificates": "position INTEGER, pem TEXT",
	// §2.8
	"backups": "id INTEGER, file_name TEXT, made_at INTEGER, added_at INTEGER, reason TEXT, upgrade_to TEXT, before_change TEXT, " +
		"pinned INTEGER, made_without_check INTEGER, made_at_unknown INTEGER, damaged_at INTEGER, damage_detail TEXT, bytes INTEGER, content_sha256 TEXT, " +
		"picture_set_id INTEGER",
	// Task 5.A7b (owner 2026-12-21: "2 - yes, fix it"): the pictures a backup needs, as a set the backups needing the
	// same pictures share (backup_pictures, one row a backup and picture, grew with backups × pictures).
	"backup_picture_sets": "id INTEGER",
	"backup_set_pictures": "set_id INTEGER, picture_sha256 TEXT",
	// Task R3.6b (S9): which picture each name of an older backup was, from its release's record.
	"backup_picture_names": "backup_id INTEGER, path TEXT, picture_sha256 TEXT",
	"db_health": "id INTEGER, last_full_check_at INTEGER, last_full_check TEXT, damaged_at INTEGER, " +
		"damaged_found_by TEXT, damage_detail TEXT",
	// §2.9
	"notices":      "id INTEGER, kind TEXT, subject TEXT, raised_at INTEGER, count INTEGER, about_at INTEGER, detail TEXT",
	"notice_items": "notice_id INTEGER, position INTEGER, subject TEXT, kind TEXT, detail TEXT",
	// phase 2.4, controller's ruling NC1 (2026-11-29): the listing's lines as typed facts
	"upgrade_changes": "notice_id INTEGER, seq INTEGER, kind TEXT, place_kind TEXT, place_id TEXT, place_name TEXT, " +
		"place_dashboard TEXT, place_tab TEXT, place_folder TEXT, place_part TEXT, field TEXT, reason TEXT, shows_now TEXT, " +
		"old_value TEXT, old_kind TEXT, new_value TEXT, new_kind TEXT, count INTEGER, detail TEXT, shortened INTEGER, about_at INTEGER",
	// Task R3.6b: what a folder made bigger pushed down, named on its line
	"upgrade_change_moved": "notice_id INTEGER, seq INTEGER, position INTEGER, item_id TEXT, name TEXT, kind TEXT, x INTEGER, y INTEGER",
	"once_done":            "name TEXT, done_at INTEGER",
	// §2.10
	"data_facts":     "id INTEGER, last_run_version TEXT, status_tracking_since_at INTEGER",
	"admin":          "id INTEGER, username TEXT, password_hash TEXT, must_change_password INTEGER",
	"sessions":       "token_hash BLOB, created_at INTEGER, last_used_at INTEGER, expires_at INTEGER",
	"server_secrets": "name TEXT, value BLOB, created_at INTEGER",
	"version_check": "id INTEGER, last_try_at INTEGER, last_try TEXT, failure_detail TEXT, latest_version TEXT, " +
		"latest_url TEXT, latest_known_at INTEGER",
	// §2.12, with added_at and last_seen_at (owner, 2026-11-28: "Keep "added" (Recommended)", "Keep "last seen"
	// (Recommended)")
	"helpers": "id TEXT, name TEXT, secret_hash BLOB, added_at INTEGER, paired_at INTEGER, last_seen_at INTEGER, " +
		"last_hello_at INTEGER, " +
		"hello_protocol INTEGER, hello_os TEXT, hello_arch TEXT, hello_version TEXT, hello_account TEXT, " +
		"name_shortened INTEGER, os_shortened INTEGER, arch_shortened INTEGER, version_shortened INTEGER, account_shortened INTEGER, " +
		"uninstalled_at INTEGER", // Task 5.B1b, W3
	"helper_codes":     "hash BLOB, expires_at INTEGER, used_at INTEGER",
	"helper_move_keys": "helper_id TEXT, public_key BLOB",
	// §2.13
	"picture_removals": "id INTEGER, happened_at INTEGER, event TEXT, file_name TEXT, copied_icons INTEGER, " +
		"copied_backgrounds INTEGER",
	"removed_pictures": "removal_id INTEGER, position INTEGER, kind TEXT, address TEXT, reason TEXT",
	"removed_picture_uses": "removal_id INTEGER, position INTEGER, use_no INTEGER, dashboard TEXT, place TEXT, dashboard_id TEXT, " +
		"tab_id TEXT, item_id TEXT, row_table TEXT, row_id INTEGER",
	// §2.11 (phase 1.7, with the controller's rulings of 2026-11-28: A–H)
	"scan": "id INTEGER, source TEXT, ranges TEXT, intensity TEXT, domain_tried TEXT, state TEXT, started_at INTEGER, " +
		"finished_at INTEGER, progress_total INTEGER, progress_done INTEGER, failure TEXT, " +
		"time_limit_minutes INTEGER, warnings_lost INTEGER, run_token INTEGER, file_found INTEGER, file_not_read INTEGER, " +
		"file_nmap_other INTEGER, file_nmap_skipped INTEGER, file_nmap_unreadable INTEGER, file_caddy_unreadable INTEGER, " +
		"file_json_unreadable INTEGER, file_npm_unreadable INTEGER, file_caddy_no_sites INTEGER, " +
		"file_proxy_not_paired INTEGER, file_proxy_no_address INTEGER, file_proxy_too_deep INTEGER, " +
		"file_proxy_sites INTEGER, file_proxy_patterns INTEGER",
	"scan_hosts": "address TEXT, name TEXT",
	"scan_results": "id INTEGER, host TEXT, port INTEGER, url TEXT, detector_id INTEGER, confidence TEXT, " +
		"category_id INTEGER, name TEXT, description TEXT, icon_choice TEXT, icon_id INTEGER, page_icon_url TEXT, " +
		"http_code INTEGER, server TEXT, name_source TEXT, file_address TEXT, no_site_name TEXT, internet INTEGER, cert_not_valid INTEGER, path_word INTEGER, " +
		"choice TEXT, edit_name TEXT, edit_url TEXT, edit_description TEXT, edit_icon_choice TEXT, edit_icon_id INTEGER, " +
		"edit_colour TEXT, edit_opacity REAL, edit_text_opacity REAL, edit_icon_opacity REAL, edit_text_colour TEXT, " +
		"edit_icon_backing TEXT, edit_open_mode TEXT, edit_size TEXT, edit_away_url TEXT, edit_status_check INTEGER, " +
		"edit_check_timeout_seconds INTEGER, edit_check_must_contain TEXT, domain_check TEXT, domain_url TEXT, " +
		"domain_address_url TEXT, domain_app TEXT, domain_error_code INTEGER, domain_why TEXT, domain_target TEXT, domain_port INTEGER, edited INTEGER, " +
		"category_gone INTEGER",
	"scan_result_paths":    "result_id INTEGER, position INTEGER, url TEXT",
	"scan_result_behind":   "result_id INTEGER, position INTEGER, address TEXT",
	"scan_result_up_codes": "result_id INTEGER, from_code INTEGER, to_code INTEGER",
	"scan_left_out": "host TEXT, port INTEGER, path TEXT, reason TEXT, http_code INTEGER, target TEXT, " +
		"target_port INTEGER, fetch_failure TEXT",
	"scan_gateway":         "id INTEGER, address TEXT, name TEXT, kind TEXT, state TEXT, problem TEXT, in_range INTEGER",
	"scan_gateway_ports":   "position INTEGER, port INTEGER",
	"scan_slow_hosts":      "host TEXT, stopped TEXT",
	"scan_slow_host_ports": "host TEXT, port INTEGER",
	"scan_file_entries": "position INTEGER, file_group TEXT, address TEXT, reason TEXT, http_code INTEGER, target TEXT, " +
		"fetch_failure TEXT, no_answer TEXT, name TEXT, link TEXT, no_site_name TEXT",
	"scan_warnings": "position INTEGER, kind TEXT, subject TEXT, count INTEGER, total INTEGER, detail TEXT",
	"detectors": "id INTEGER, builtin_key TEXT, name TEXT, description TEXT, icon_choice TEXT, icon_id INTEGER, " +
		"category_id INTEGER, url_path TEXT, confidence TEXT, enabled INTEGER, changed INTEGER, " +
		"based_on_fingerprint TEXT, created_at INTEGER, updated_at INTEGER",
	"detector_ports": "detector_id INTEGER, port INTEGER",
	"detector_rules": "detector_id INTEGER, kind TEXT, position INTEGER, value TEXT",
}

const categoryColumns = "id INTEGER, builtin_key TEXT, name TEXT, icon_choice TEXT, icon_id INTEGER, position INTEGER"

// wantIndexes are the design's named indexes (UNIQUE and PRIMARY KEY make their own, unnamed). The
// tabs' and items' order indexes went at the phase 1.1 review: their UNIQUE rules already make them
// (owner, 2026-11-28: "Both as recommended").
var wantIndexes = map[string]string{
	"sessions_by_expiry": "sessions",
	// One notice per kind and subject, "no subject" counted as one (owner/controller, 2026-11-28, phase 1.6 Q3):
	// SQL's UNIQUE (kind, subject) lets in any number of rows with no subject.
	"notices_one_per_kind_subject": "notices",
	// A passive answer has no port, and SQL's UNIQUE lets any number of rows with an empty port in: the same
	// result once (review 1, finding 7).
	"scan_results_one_each": "scan_results",
	// Finding a picture's backups: a delete from picture_files checks it, and Check database and the backup reuse
	// count look a picture up by it (Task 5.A3b, layout review #7; a set's pictures since Task 5.A7b).
	"backup_set_pictures_by_picture": "backup_set_pictures",
	// A set's backups: a set is deleted once no backup uses it (Task 5.A7b).
	"backups_by_picture_set": "backups",
}

func TestFreshDatabaseHasExactlyTheDesignsTables(t *testing.T) {
	db := created(t)
	rows, err := db.Query(`SELECT name, type, tbl_name FROM sqlite_schema WHERE name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	gotTables := map[string]bool{}
	gotIndexes := map[string]string{}
	for rows.Next() {
		var name, typ, tbl string
		if err := rows.Scan(&name, &typ, &tbl); err != nil {
			t.Fatal(err)
		}
		switch typ {
		case "table":
			gotTables[name] = true
		case "index":
			gotIndexes[name] = tbl
		default:
			t.Errorf("unexpected %s %q in the schema", typ, name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	_ = rows.Close()
	for name := range wantTables {
		if !gotTables[name] {
			t.Errorf("table %s is missing", name)
		}
	}
	for name := range gotTables {
		if _, ok := wantTables[name]; !ok {
			t.Errorf("table %s isn't in the design", name)
		}
	}
	for name, tbl := range wantIndexes {
		if gotIndexes[name] != tbl {
			t.Errorf("index %s on %s: got it on %q", name, tbl, gotIndexes[name])
		}
	}
	for name := range gotIndexes {
		if _, ok := wantIndexes[name]; !ok {
			t.Errorf("index %s isn't in the design", name)
		}
	}
	for name, want := range wantTables {
		if !gotTables[name] {
			continue
		}
		if got := columnsOf(t, db, name); got != want {
			t.Errorf("table %s columns:\n got: %s\nwant: %s", name, got, want)
		}
	}
	// 54: upgrade_changes (phase 2.4, controller's ruling NC1, 2026-11-29); 55: upgrade_change_moved (Task R3.6b);
	// 56: backup_picture_names (Task R3.6b, the controller's ruling on S9: an old backup's file is never rewritten);
	// 57: host_names (Task 5.A5c, owner 2026-12-20: Other names for HOPS); 58: backup_pictures became
	// backup_picture_sets and backup_set_pictures (Task 5.A7b, owner 2026-12-21: "2 - yes, fix it").
	if len(wantTables) != 58 {
		t.Errorf("the design's tables (phases 1.1, 1.7 and 2.4, R3.6b, 5.A5c and 5.A7b) are 58, the list here has %d", len(wantTables))
	}
}

func columnsOf(t *testing.T, db *sql.DB, table string) string {
	t.Helper()
	rows, err := db.Query(`SELECT name, type FROM pragma_table_info(?) ORDER BY cid`, table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var n, typ string
		if err := rows.Scan(&n, &typ); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, n+" "+typ)
	}
	return strings.Join(cols, ", ")
}

func TestEveryTableIsStrict(t *testing.T) {
	db := created(t)
	rows, err := db.Query(`SELECT name, strict FROM pragma_table_list WHERE schema = 'main' AND type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var name string
		var strict int
		if err := rows.Scan(&name, &strict); err != nil {
			t.Fatal(err)
		}
		n++
		if strict != 1 {
			t.Errorf("table %s isn't STRICT", name)
		}
	}
	if n != len(wantTables) {
		t.Errorf("read %d tables, want %d", n, len(wantTables))
	}
}

func TestAWrongTypeIsRefusedAndNamesTheColumn(t *testing.T) {
	db := created(t)
	_, err := db.Exec(`UPDATE settings SET server_port = 'eighty' WHERE id = 1`)
	if err == nil || !strings.Contains(err.Error(), "settings.server_port") {
		t.Fatalf("text in an INTEGER column: got %v, want a refusal naming settings.server_port", err)
	}
	_, err = db.Exec(`INSERT INTO once_done (name, done_at) VALUES ('x', '2026-11-28T10:00:00Z')`)
	if err == nil || !strings.Contains(err.Error(), "once_done.done_at") {
		t.Fatalf("a moment as text: got %v, want a refusal naming once_done.done_at", err)
	}
}

func TestSettingsStartAsOneEmptyRow(t *testing.T) {
	db := created(t)
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM settings`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("settings rows: %d, %v; want 1", n, err)
	}
	// Every setting empty: every one at its default (design §2.7).
	cols := strings.Split(wantTables["settings"], ", ")
	for _, c := range cols[1:] {
		name := strings.Fields(c)[0]
		var isNull bool
		if err := db.QueryRow(`SELECT ` + name + ` IS NULL FROM settings WHERE id = 1`).Scan(&isNull); err != nil {
			t.Fatal(err)
		}
		if !isNull {
			t.Errorf("settings.%s isn't empty in a new database", name)
		}
	}
	if _, err := db.Exec(`INSERT INTO settings (id) VALUES (2)`); err == nil {
		t.Error("a second settings row was accepted")
	}
}

func TestCreateRefusesADatabaseThatHasTheTablesAlready(t *testing.T) {
	db := created(t)
	err := Create(context.Background(), db)
	if err == nil {
		t.Fatal("Create ran twice over the same database without a word")
	}
	if !strings.Contains(err.Error(), "dashboards") {
		t.Errorf("the refusal doesn't name the table: %v", err)
	}
}

func TestCreateIsAllOrNothing(t *testing.T) {
	db := openTest(t)
	// A table the schema makes, already there in another shape: Create fails part-way and must leave
	// nothing of its own behind.
	if _, err := db.Exec(`CREATE TABLE once_done (x INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if err := Create(context.Background(), db); err == nil {
		t.Fatal("Create succeeded over a clashing table")
	}
	var names []string
	rows, err := db.Query(`SELECT name FROM sqlite_schema WHERE name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		_ = rows.Scan(&n)
		names = append(names, n)
	}
	if !slices.Equal(names, []string{"once_done"}) {
		t.Errorf("after a failed Create the database holds %v, want only the clashing table", names)
	}
}

// A notice is one per kind and subject, "no subject" counted as one, by its one expression index; a plain
// UNIQUE (kind, subject) beside it added no rule (it lets any number of rows with no subject in) and is gone
// (schema batch #13). The rule still holds both ways.
func TestNoticesHaveOneRuleForOnePerKindAndSubject(t *testing.T) {
	db := created(t)
	var names []string
	rows, err := db.Query(`SELECT name FROM pragma_index_list('notices') ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(names, ", "); got != "notices_one_per_kind_subject" {
		t.Errorf("notices' indexes are %q; want only notices_one_per_kind_subject", got)
	}
	for _, subject := range []any{nil, "hops-backup-x"} {
		if _, err := db.Exec(`INSERT INTO notices (kind, subject, raised_at) VALUES ('backup-failed', ?, 1)`, subject); err != nil {
			t.Fatal(err)
		}
		_, err := db.Exec(`INSERT INTO notices (kind, subject, raised_at) VALUES ('backup-failed', ?, 2)`, subject)
		if err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
			t.Errorf("a second notice of the same kind and subject %v: got %v, want it refused", subject, err)
		}
	}
}
