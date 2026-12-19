package store

import (
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Discovery's tables (design §2.11; plan phase 1.7), with the controller's rulings of 2026-11-28 (A–H):
// a result may have no port (a passive answer); what the screens read of today's raw_fingerprint is columns
// and two child tables; the page's own icon is its source address only (no picture is stored until Add);
// one typed column per fact a file check's upload found; a slow machine that didn't run out of time; the
// domain check's values; warnings_lost; warnings with a total and a detail. The scan's typed name ("label")
// goes (owner, 2026-11-28: "Remove it"). scan_replaced goes too (controller, review 1 ruling 9: nothing has
// written it since Task 110, and old scans are cleared at the upgrade).
//
// Keep rule (owner: "Everything stored has a limit"): only the latest scan or file check is kept. Starting
// a new one, or Clear, deletes every row of these tables first (ClearScan), so they hold one scan's rows at
// most, and each list is bounded by what that one scan can find.

// isIn is "col is one of list" for a column that may be empty (an empty column is in no list; a bare IN
// would let a CHECK pass on NULL).
func isIn(col string, list []string) string {
	return "coalesce(" + col + " IN (" + sqlList(list) + "), 0)"
}

// exactlyFor is the rule "col is set exactly when cond".
func exactlyFor(col, cond string) string { return "(" + cond + ") = (" + col + " IS NOT NULL)" }

func discoveryTables() ([]Table, error) {
	scan, err := scanTable()
	if err != nil {
		return nil, err
	}
	// detectors before the results that point at them.
	return []Table{detectorsTable(), detectorPortsTable(), detectorRulesTable(),
		scan, scanHostsTable(), scanResultsTable(), scanResultPathsTable(), scanResultBehindTable(),
		scanResultUpCodesTable(), scanLeftOutTable(), scanGatewayTable(), scanGatewayPortsTable(),
		scanSlowHostsTable(), scanSlowHostPortsTable(), scanFileEntriesTable(), scanWarningsTable()}, nil
}

// fileFacts are what a file check's upload read from its file (today's FileUploadNotes, discovery/filesites.go),
// one typed column each (controller, ruling D): counts, then yes/no facts. No file name: none is kept today.
var fileFacts = []struct {
	col   string
	yesNo bool
}{
	{"file_found", false}, {"file_not_read", false}, {"file_nmap_other", false}, {"file_nmap_skipped", false},
	{"file_nmap_unreadable", true}, {"file_caddy_unreadable", true}, {"file_json_unreadable", true},
	{"file_npm_unreadable", true}, {"file_caddy_no_sites", true},
	{"file_proxy_not_paired", false}, {"file_proxy_no_address", false},
	{"file_proxy_too_deep", false}, {"file_proxy_sites", false}, {"file_proxy_patterns", false},
}

// §2.11: at most one row, the latest scan or file check.
func scanTable() (Table, error) {
	d, ok := definitionFor(settings.KeyDiscoveryMaxScanMinutes)
	if !ok {
		return Table{}, missingDefinition("time_limit_minutes", settings.KeyDiscoveryMaxScanMinutes)
	}
	limit, err := settingCol("time_limit_minutes", d) // the limit the scan reached, as the setting allows it
	if err != nil {
		return Table{}, err
	}
	cols := []Col{
		oneRow(),
		choice("source", "TEXT NOT NULL", ScanSources),
		notEmpty("ranges", "TEXT"), // what was scanned, as typed (network only)
		choice("intensity", "TEXT", ScanIntensities),
		notEmpty("domain_tried", "TEXT"), // the domain links were tried on; empty = Your domain was off
		choice("state", "TEXT NOT NULL", ScanStates),
		moment("started_at", "INTEGER NOT NULL"),
		moment("finished_at", "INTEGER"),
		atLeast("progress_total", "INTEGER NOT NULL DEFAULT 0", 0),
		atLeast("progress_done", "INTEGER NOT NULL DEFAULT 0", 0),
		choice("failure", "TEXT", ScanFailures),
		limit,
		yesNo("warnings_lost", "INTEGER NOT NULL DEFAULT 0"), // a warning couldn't be saved (ruling G)
		// The run a worker writes for: a random number that never repeats, also across Clear (review 1, ruling 1).
		col("run_token", "INTEGER NOT NULL"),
	}
	var facts []string
	for _, f := range fileFacts {
		if f.yesNo {
			cols = append(cols, yesNo(f.col, "INTEGER"))
		} else {
			cols = append(cols, atLeast(f.col, "INTEGER", 0))
		}
		facts = append(facts, "(source = 'file') = ("+f.col+" IS NOT NULL)")
	}
	return Table{Name: "scan", Cols: cols, Checks: []Check{
		{"a range and an intensity exactly for a network scan, and Your domain only on one",
			"(source = 'network') = (intensity IS NOT NULL AND ranges IS NOT NULL) AND (domain_tried IS NULL OR source = 'network')"},
		{"the file's facts exactly for a check of a file", strings.Join(facts, " AND ")},
		{"finished_at set exactly when the scan isn't running", "(state = 'running') = (finished_at IS NULL)"},
		{"failure set exactly for a failed scan", "(state = 'failed') = (failure IS NOT NULL)"},
		{"time_limit_minutes set exactly for a scan that reached its time limit", exactlyFor("time_limit_minutes", "failure IS 'time-limit'")},
		{"progress_done no more than progress_total", "progress_done <= progress_total"},
	}}, nil
}

// scanHostsTable: each machine once (today its name was repeated in four tables).
func scanHostsTable() Table {
	return Table{Name: "scan_hosts", Cols: []Col{
		notEmpty("address", "TEXT PRIMARY KEY"),
		notEmpty("name", "TEXT"),
	}}
}

// The left-out and file-entry reasons that carry a value.
var (
	redirectReasons     = []string{"redirect", "redirect-same-host", "redirect-same-host-closed"}
	sameHostReasons     = []string{"redirect-same-host", "redirect-same-host-closed"}
	fetchFailureReasons = []string{"unfinished", "redirect-dead"}
	fileTargetReasons   = []string{"redirect", "redirect-no-answer", "redirect-not-looked-up", "other-address", "favourite-other"}
)

func scanResultsTable() Table {
	cols := []Col{
		// A result's id never repeats, also across scans and Clear (AUTOINCREMENT): an id from an earlier scan
		// is never taken for one of the latest scan's results (R3).
		noted(col("id", "INTEGER PRIMARY KEY AUTOINCREMENT"),
			"AUTOINCREMENT: an id is never reused, so a page still showing an older scan can't act on a new result"),
		col("host", "TEXT NOT NULL REFERENCES scan_hosts(address) ON DELETE CASCADE"),
		between("port", "INTEGER", 1, 65535), // empty: a passive answer with no port (SNMP, SSDP; ruling A)
		notEmpty("url", "TEXT NOT NULL"),
		// built-ins by thin row (decision 2)
		noted(col("detector_id", "INTEGER NOT NULL REFERENCES detectors(id) ON DELETE RESTRICT"), noIndex),
		choice("confidence", "TEXT NOT NULL", Confidences),
		col("category_id", "INTEGER REFERENCES discovery_categories(id) ON DELETE RESTRICT"), // empty = Other
		col("name", "TEXT NOT NULL"),
		col("description", "TEXT"),
	}
	cols = append(cols, iconCols()...) // the icon its tile gets: the detector's, or an icon that is already HOPS's
	cols = append(cols,
		// The page's own icon: its address only. Its picture is kept in memory while the scan is the latest
		// and saved through the one door only at Add (owner, 2026-11-28).
		notEmpty("page_icon_url", "TEXT"),
		// What the screens read of today's raw_fingerprint (ruling C).
		noted(between("http_code", "INTEGER", 100, 999), sentCode),
		col("server", "TEXT"),
		choice("name_source", "TEXT", NameSources),
		notEmpty("file_address", "TEXT"), // a file check's row: the file's address as written
		notEmpty("no_site_name", "TEXT"), // a file check's row: the name that gave no site
		// A file check's row of an internet site: its page icon is fetched again at Add only from the internet,
		// never from your home network (3.7c review S1).
		yesNo("internet", "INTEGER NOT NULL DEFAULT 0"),
		// A file check's row of an internet site whose security certificate isn't valid: named by its address, with
		// nothing taken from its page (owner ruling N1, 2026-12-12).
		yesNo("cert_not_valid", "INTEGER NOT NULL DEFAULT 0"),
		yesNo("path_word", "INTEGER NOT NULL DEFAULT 0"),
		choice("choice", "TEXT NOT NULL DEFAULT 'none'", ResultChoices),
		// The admin's Edit… changes (today curate_overrides JSON): empty = HOPS's suggestion.
		notBlank("edit_name", "TEXT"),
		notEmpty("edit_url", "TEXT"),
		col("edit_description", "TEXT"),
		choice("edit_icon_choice", "TEXT", EditIconChoices), // "page": the page's own icon (page_icon_url)
		noted(col("edit_icon_id", "INTEGER REFERENCES icons(id) ON DELETE RESTRICT"), noIndex),
		colour("edit_colour"),
		opacity("edit_opacity"), opacity("edit_text_opacity"), opacity("edit_icon_opacity"),
		choice("edit_text_colour", "TEXT", StoredTextColours), // empty = automatic, as on a tile
		colour("edit_icon_backing"),
		choice("edit_open_mode", "TEXT", OpenModes),
		choice("edit_size", "TEXT", Sizes),
		notEmpty("edit_away_url", "TEXT"),
		yesNo("edit_status_check", "INTEGER"),
		noted(between("edit_check_timeout_seconds", "INTEGER", 1, configdoc.MaxTileTimeoutSeconds), waitNote),
		notEmpty("edit_check_must_contain", "TEXT"),
		// The check of the row's link on Your domain (ruling F); the name tried is domain_url's host.
		choice("domain_check", "TEXT", DomainChecks),
		col("domain_url", "TEXT"),
		col("domain_address_url", "TEXT"), // the row's link by its address, to switch back to
		col("domain_app", "TEXT"),
		// What answered instead was an error page nothing named: its code (owner, 2026-12-11: "a different app
		// (an error page, code 502)").
		between("domain_error_code", "INTEGER", 400, 999),
		choice("domain_why", "TEXT", DomainWhys),
		col("domain_target", "TEXT"),
		between("domain_port", "INTEGER", 1, 65535),
		yesNo("edited", "INTEGER NOT NULL DEFAULT 0"), // the results page's Edited mark (review 1, finding 4)
		// Its category was deleted while the scan ran: it is in Other, with today's note (review 1, ruling 13).
		yesNo("category_gone", "INTEGER NOT NULL DEFAULT 0"),
	)
	return Table{Name: "scan_results", Cols: cols,
		Checks: []Check{
			iconRule,
			{"edit_icon_id set exactly when edit_icon_choice is icon", "(edit_icon_choice IS 'icon') = (edit_icon_id IS NOT NULL)"},
			{"the tried link and the row's address link set exactly with a domain check",
				"(domain_check IS NULL) = (domain_url IS NULL) AND (domain_check IS NULL) = (domain_address_url IS NULL)"},
			{"domain_app only on a different app", "domain_app IS NULL OR domain_check IS 'different'"},
			{"domain_error_code only on a different app nothing named",
				"domain_error_code IS NULL OR (domain_check IS 'different' AND domain_app IS NULL)"},
			{"domain_why only with no answer", "domain_why IS NULL OR domain_check IS 'no-answer'"},
			{"domain_target only on a redirect", "domain_target IS NULL OR domain_check IS 'redirect'"},
			{"domain_port set exactly for a link another port uses", exactlyFor("domain_port", "domain_check IS 'used-by-port'")},
			{"a page icon chosen only where the page has one", "edit_icon_choice IS NOT 'page' OR page_icon_url IS NOT NULL"},
			{"category_gone only on a result in Other", "category_gone = 0 OR category_id IS NULL"},
		},
		// Several detectors may name one port (each its own row), and a machine may give several passive
		// answers with no port: the detector is part of what makes a row one (ruling A). An empty port counts
		// as one value here, which SQL's UNIQUE wouldn't do (review 1, finding 7).
		Indexes: []string{"CREATE UNIQUE INDEX scan_results_one_each ON scan_results(host, ifnull(port, 0), url, detector_id)"}}
}

// scanResultPathsTable: a file check's row's other addresses (the other pages a path word found on its site),
// offered in its Other addresses list.
func scanResultPathsTable() Table {
	return Table{Name: "scan_result_paths", Cols: []Col{
		col("result_id", "INTEGER NOT NULL REFERENCES scan_results(id) ON DELETE CASCADE"),
		atLeast("position", "INTEGER NOT NULL", 0),
		notEmpty("url", "TEXT NOT NULL"),
	}, Keys: []string{"PRIMARY KEY (result_id, position)", "UNIQUE (result_id, url)"}}
}

// scanResultBehindTable: the addresses behind a file check's row's name (today raw_fingerprint's behind).
func scanResultBehindTable() Table {
	return Table{Name: "scan_result_behind", Cols: []Col{
		col("result_id", "INTEGER NOT NULL REFERENCES scan_results(id) ON DELETE CASCADE"),
		atLeast("position", "INTEGER NOT NULL", 0),
		notEmpty("address", "TEXT NOT NULL"),
	}, Keys: []string{"PRIMARY KEY (result_id, position)"}}
}

// scanResultUpCodesTable: the "up" status codes the admin chose in Edit… (as link_tile_up_codes).
func scanResultUpCodesTable() Table {
	return Table{Name: "scan_result_up_codes", Cols: []Col{
		col("result_id", "INTEGER NOT NULL REFERENCES scan_results(id) ON DELETE CASCADE"),
		noted(between("from_code", "INTEGER NOT NULL", 100, configdoc.MaxUpCode), typedCodes),
		between("to_code", "INTEGER NOT NULL", 100, configdoc.MaxUpCode),
	},
		Checks: []Check{{"from_code no more than to_code", "from_code <= to_code"}},
		Keys:   []string{"PRIMARY KEY (result_id, from_code)"}}
}

func scanLeftOutTable() Table {
	return Table{Name: "scan_left_out", Cols: []Col{
		col("host", "TEXT NOT NULL REFERENCES scan_hosts(address) ON DELETE CASCADE"),
		between("port", "INTEGER NOT NULL", 1, 65535),
		col("path", "TEXT NOT NULL DEFAULT ''"),
		// isIn's coalesce does nothing on a NOT NULL column; one helper for "is one of" everywhere (schema review #11).
		noted(choice("reason", "TEXT NOT NULL", LeftOutReasons),
			"never empty, yet the rules below use the same empty-safe test as columns that may be empty"),
		noted(between("http_code", "INTEGER", 100, 999), sentCode),
		notEmpty("target", "TEXT"), // where it sends visitors: host and port only, or the same machine's link
		between("target_port", "INTEGER", 1, 65535),
		choice("fetch_failure", "TEXT", FetchFailures),
	},
		Checks: []Check{
			{"http_code set exactly for an answer that isn't a page", exactlyFor("http_code", "reason = 'status'")},
			{"target set exactly for a redirect", exactlyFor("target", isIn("reason", redirectReasons))},
			{"target_port set exactly for a redirect to the same machine", exactlyFor("target_port", isIn("reason", sameHostReasons))},
			{"fetch_failure set exactly for a page that stopped or a redirect that didn't answer",
				exactlyFor("fetch_failure", isIn("reason", fetchFailureReasons))},
		},
		Keys: []string{"PRIMARY KEY (host, port, path)"}}
}

// gatewayAddressStates: the gateway states that name the address HOPS found.
var gatewayAddressStates = []string{"checked", "excluded", "not-checked", "stopped", "out-of-time"}

func scanGatewayTable() Table {
	return Table{Name: "scan_gateway", Cols: []Col{
		oneRow(),
		notEmpty("address", "TEXT"),
		notEmpty("name", "TEXT"),
		choice("kind", "TEXT", GatewayKinds),
		choice("state", "TEXT NOT NULL", GatewayStates),
		choice("problem", "TEXT", GatewayProblems),
		yesNo("in_range", "INTEGER"), // empty where the state doesn't check it
	},
		Checks: []Check{
			{"problem set exactly when the gateway wasn't found or wasn't checked",
				exactlyFor("problem", "state IN ('not-found', 'skipped')")},
			{"an address wherever the state or the problem names one",
				"address IS NOT NULL OR NOT (" + isIn("state", gatewayAddressStates) + " OR " +
					isIn("problem", []string{"never-scans", "not-home"}) + ")"},
		}}
}

// scanGatewayPortsTable: the gateway's ports that answered, in the order tried (today scan_gateway.answered).
func scanGatewayPortsTable() Table {
	return Table{Name: "scan_gateway_ports", Cols: []Col{
		atLeast("position", "INTEGER PRIMARY KEY", 0),
		between("port", "INTEGER NOT NULL UNIQUE", 1, 65535),
	}}
}

// scanSlowHostsTable: a machine the scan ran out of time on, or whose ports stopped answering. stopped
// empty: it didn't run out of time, and the store's code keeps at least one stopped port for it (ruling E).
func scanSlowHostsTable() Table {
	return Table{Name: "scan_slow_hosts", Cols: []Col{
		col("host", "TEXT PRIMARY KEY REFERENCES scan_hosts(address) ON DELETE CASCADE"),
		choice("stopped", "TEXT", SlowHostStops),
	}}
}

func scanSlowHostPortsTable() Table {
	return Table{Name: "scan_slow_host_ports", Cols: []Col{
		col("host", "TEXT NOT NULL REFERENCES scan_slow_hosts(host) ON DELETE CASCADE"),
		between("port", "INTEGER NOT NULL", 1, 65535),
	}, Keys: []string{"PRIMARY KEY (host, port)"}}
}

// fileReasonRule: each group's reasons, and no reason in a group without any; in every group, a copy of an address
// the file already has (scanfacts.FileCopy).
func fileReasonRule() string {
	var b strings.Builder
	b.WriteString("CASE file_group")
	for _, g := range fileGroupReasons {
		b.WriteString(" WHEN '" + g.group + "' THEN (reason IS '" + scanfacts.FileCopy + "' OR " + isIn("reason", g.reasons) + ")")
	}
	b.WriteString(" ELSE (reason IS NULL OR reason IS '" + scanfacts.FileCopy + "') END")
	return b.String()
}

// scanFileEntriesTable: every address of a file check that didn't become a row, in its group with why. The
// counts of the groups are worked out from these rows, so they can't disagree. A backup keeps them all, like a
// scan's results (phase 3.7c, E2).
func scanFileEntriesTable() Table {
	return Table{Name: "scan_file_entries", Cols: []Col{
		atLeast("position", "INTEGER PRIMARY KEY", 0),
		// test-build: in not-checked the address was off this computer; in not-page, where it sent HOPS on to; only a
		// dev test build writes it (DDL review 2, #4).
		noted(choice("file_group", "TEXT NOT NULL", FileGroups),
			"test-build is a reason in 2 groups, at 2 different moments; only a dev test build writes it"),
		notEmpty("address", "TEXT NOT NULL"),
		// A copy of an address the file already has is listed in its first occurrence's group, with that group's
		// values: HOPS treats the two as one address, so the copy says what happened to the first. The values tied to
		// the first occurrence's own reason stay on that row only.
		noted(choice("reason", "TEXT", FileEntryReasons), "a copy keeps its group's values, not its reason's"),
		noted(between("http_code", "INTEGER", 100, 999), sentCode),
		notEmpty("target", "TEXT"),
		choice("fetch_failure", "TEXT", FetchFailures),
		choice("no_answer", "TEXT", NoAnswerCauses),
		notEmpty("name", "TEXT"),         // behind your proxy: the name that forwards to it
		notEmpty("link", "TEXT"),         // shares a result: that result's address (only same-page: a copy never has one)
		notEmpty("no_site_name", "TEXT"), // its name gave no site, so HOPS checked this address instead
	},
		Checks: []Check{
			{"a reason from its group's list, and none in a group without one", fileReasonRule()},
			{"http_code set exactly for an answer that isn't a page", exactlyFor("http_code", "reason IS 'status'")},
			// favourite-other's target is how its address starts (mailto:, …), not where a page sends you.
			{"target set exactly for a redirect or a favourite that isn't a website", exactlyFor("target", isIn("reason", fileTargetReasons))},
			{"fetch_failure set exactly for a page that stopped loading", exactlyFor("fetch_failure", "reason IS 'unfinished'")},
			{"no_answer set exactly for an address, or a redirect's page, that gave no answer",
				exactlyFor("no_answer", "file_group = 'no-answer' OR reason IS 'redirect-no-answer'")},
			{"name set exactly for an address behind your proxy", exactlyFor("name", "file_group = 'behind'")},
			{"link set exactly for an address that shares a result", exactlyFor("link", "reason IS 'same-page'")},
		}}
}

// scanWarningsTable: a scan's warnings as facts. Their kinds grow every release, so HOPS's code checks them,
// not a CHECK list (decision 12); an unknown kind is shown, never dropped.
func scanWarningsTable() Table {
	return Table{Name: "scan_warnings", Cols: []Col{
		atLeast("position", "INTEGER PRIMARY KEY", 0),
		custom("kind", "TEXT NOT NULL", "a kind HOPS's code names, starting with a lower-case letter", "kind GLOB '[a-z]*'"),
		col("subject", "TEXT"),
		atLeast("count", "INTEGER", 1), // empty = none (nullCount), never 0
		atLeast("total", "INTEGER", 1),
		col("detail", "TEXT"), // a cause the warning's words name (warningWordsIn)
	},
		// As scan's progress: a warning's count is part of its total ("3 of 10 addresses"; DDL review 2, #7).
		Checks: []Check{{"count no more than total", "count IS NULL OR total IS NULL OR count <= total"}}}
}

// detectorsTable: a built-in that is used or switched off (a thin row: its key, and Off when you switched it off,
// never a copy of HOPS's definition), or changed (your copy, stored whole, with the fingerprint of the built-in it
// was changed from: decision 9), and yours.
func detectorsTable() Table {
	cols := []Col{
		col("id", "INTEGER PRIMARY KEY"),
		custom("builtin_key", "TEXT UNIQUE", "a namespace and a name, e.g. core/plex", "builtin_key GLOB '?*/?*'"),
		notBlank("name", "TEXT"),
		col("description", "TEXT"),
	}
	cols = append(cols, iconCols()...)
	cols = append(cols,
		col("category_id", "INTEGER REFERENCES discovery_categories(id) ON DELETE RESTRICT"),
		noted(notEmpty("url_path", "TEXT"), `"Page to open": the page a found tile opens, added to its address; empty = /`),
		choice("confidence", "TEXT", Confidences),
		noted(yesNo("enabled", "INTEGER NOT NULL DEFAULT 1"),
			"a built-in you only switched off is a thin row: its key and Off, no definition"),
		yesNo("changed", "INTEGER NOT NULL DEFAULT 0"), // 1 = holds its own definition
		custom("based_on_fingerprint", "TEXT", "16 lower-case hex digits",
			"length(based_on_fingerprint) = 16 AND based_on_fingerprint NOT GLOB '*[^0-9a-f]*'"),
		moment("created_at", "INTEGER NOT NULL"),
		moment("updated_at", "INTEGER NOT NULL"),
	)
	return Table{Name: "detectors", Cols: cols, Checks: []Check{
		iconRule,
		{"one of yours holds its own definition", "builtin_key IS NOT NULL OR (changed = 1 AND name IS NOT NULL)"},
		// Empty on a changed built-in: its origin isn't known (an old copy with no record of the built-in it was
		// changed from), so it shows out of date (controller, 2026-11-29, NC3: never a made-up fingerprint).
		{"a fingerprint only on a changed built-in (empty: its origin isn't known)",
			"based_on_fingerprint IS NULL OR (changed = 1 AND builtin_key IS NOT NULL)"},
		{"a built-in's definition only when it is changed",
			"builtin_key IS NULL OR changed = 1 OR (name IS NULL AND description IS NULL AND icon_choice IS NULL AND " +
				"category_id IS NULL AND url_path IS NULL AND confidence IS NULL)"},
		{"a definition has its confidence", "changed = 0 OR confidence IS NOT NULL"},
		{"a changed built-in has its name", "changed = 0 OR name IS NOT NULL"},
	}}
}

func detectorPortsTable() Table {
	return Table{Name: "detector_ports", Cols: []Col{
		col("detector_id", "INTEGER NOT NULL REFERENCES detectors(id) ON DELETE CASCADE"),
		between("port", "INTEGER NOT NULL", 1, 65535),
	}, Keys: []string{"PRIMARY KEY (detector_id, port)"}}
}

func detectorRulesTable() Table {
	return Table{Name: "detector_rules", Cols: []Col{
		col("detector_id", "INTEGER NOT NULL REFERENCES detectors(id) ON DELETE CASCADE"),
		noted(choice("kind", "TEXT NOT NULL", DetectorRuleKinds),
			`path: "Extra pages to check", asked for only to recognise the app; never where a tile goes`),
		atLeast("position", "INTEGER NOT NULL", 0),
		notEmpty("value", "TEXT NOT NULL"),
	}, Keys: []string{"PRIMARY KEY (detector_id, kind, position)"}}
}
