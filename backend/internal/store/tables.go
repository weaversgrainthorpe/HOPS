package store

import (
	"strconv"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Schema is every table of design §2, in the order Create makes them. Discovery's scan tables and the
// detectors' three tables came in phase 1.7 (owner, 2026-11-28: "Discovery tables move to phase 1.7";
// "Yes, with the scan tables in 1.7"; discovery_tables.go).
func Schema() ([]Table, error) {
	st, err := settingsTable()
	if err != nil {
		return nil, err
	}
	dash, err := dashboardsTable()
	if err != nil {
		return nil, err
	}
	tables := []Table{dash, tabsTable(), itemsTable(), foldersTable(), linkTilesTable(), upCodesTable(),
		noteTilesTable(), scriptTilesTable(),
		pictureFilesTable(), iconsTable(), backgroundsTable()}
	tables = append(tables, categoryTables()...)
	tables = append(tables, backgroundChoicesTable(), slideshowPicturesTable(), tileStatusTable(),
		st, trustedProxiesTable(), hostNamesTable(), syslogCertificatesTable(),
		backupPictureSetsTable(), backupSetPicturesTable(), backupsTable(), backupPictureNamesTable(), dbHealthTable(),
		noticesTable(), noticeItemsTable(), upgradeChangesTable(), upgradeChangeMovedTable(), onceDoneTable(),
		dataFactsTable(), adminTable(), sessionsTable(), serverSecretsTable(), versionCheckTable(),
		helpersTable(), helperCodesTable(), helperMoveKeysTable(),
		pictureRemovalsTable(), removedPicturesTable(), removedPictureUsesTable())
	disc, err := discoveryTables()
	if err != nil {
		return nil, err
	}
	return append(tables, disc...), nil
}

// noIndex is the note on a foreign key with no index of its own (schema review #15): the tables are small, and the
// column is read only to list what uses the row it points at (a picture's uses) or when a delete of that row checks
// it, so an index would cost every save for nothing a home lab notices.
const noIndex = "no index on purpose: small tables, read only to list what uses a row or when a delete checks them"

// iconRule: icon_id is filled exactly when the choice is "icon" (decision 3).
var iconRule = Check{"icon_id set exactly when icon_choice is icon", "(icon_choice IS 'icon') = (icon_id IS NOT NULL)"}

// noIconLookRule: a tab, a tile and a note drawn with no icon keep no icon background or icon opacity, as there is no
// icon for them (decision 4; Task 5.A3c, owner 2026-12-20; the save's NoIconDrawn). A link or remote script tile with
// nothing chosen draws the plain icon, so it keeps them; a folder's own icon has its own rules.
var noIconLookRule = func(table string) Check {
	drawn := "icon_choice IS 'icon'"
	if table == "items" {
		drawn = "kind = '" + KindFolder + "' OR " + drawn + " OR (icon_choice IS NULL AND kind IN ('" + KindLink + "', '" +
			KindScript + "'))"
	}
	return Check{"no icon background or icon opacity without an icon",
		drawn + " OR (icon_backing IS NULL AND icon_opacity IS NULL)"}
}

func iconCols() []Col {
	return []Col{
		choice("icon_choice", "TEXT", IconChoices), // empty = nothing chosen: the plain icon
		noted(col("icon_id", "INTEGER REFERENCES icons(id) ON DELETE RESTRICT"), noIndex),
	}
}

// lookCols are the look a tab, tile and folder share (design §2.2, §2.3): empty = the default.
func lookCols() []Col {
	return append(iconCols(),
		colour("icon_backing"),
		colour("colour"),
		opacity("opacity"),
		opacity("text_opacity"),
		opacity("icon_opacity"),
		choice("text_colour", "TEXT", StoredTextColours))
}

// §2.1
func dashboardsTable() (Table, error) {
	cols := []Col{
		length("id", "TEXT PRIMARY KEY", 1, 100),
		notBlank("name", "TEXT NOT NULL"),
		noted(custom("path", "TEXT NOT NULL UNIQUE", "one leading slash, then the rest", "path GLOB '/?*' AND path NOT GLOB '//*'"),
			`"/" is HOPS's own home; one part only, as the route opens it (rule below)`),
		atLeast("position", "INTEGER NOT NULL UNIQUE", 0),
		atLeast("revision", "INTEGER NOT NULL", 1),
		yesNo("admin_only", "INTEGER NOT NULL DEFAULT 0"),
		choice("new_item_size", "TEXT", Sizes), // empty = Medium (decision 5)
		choice("header_left", "TEXT", HeaderLefts),
		notEmpty("header_left_text", "TEXT"), // only with header_left own (decision 4)
		choice("header_title", "TEXT", HeaderTitles),
		notEmpty("header_title_text", "TEXT"), // only with header_title own (decision 4); empty would be a second form of the name
		// The dashboard's own settings: empty = the global setting (decision 7 for the first).
		noted(custom("status_checks_enabled", "INTEGER", "empty to follow the global setting, or 0 to turn checks off",
			"status_checks_enabled IS NULL OR status_checks_enabled = 0"),
			"empty or 0 only: a dashboard can turn checks off, never on against the global setting"),
	}
	for _, o := range dashboardOverrides {
		d, ok := definitionFor(o.key)
		if !ok {
			return Table{}, missingDefinition(o.col, o.key)
		}
		c, err := settingCol(o.col, d)
		if err != nil {
			return Table{}, err
		}
		cols = append(cols, c)
	}
	return Table{Name: "dashboards", Cols: cols,
		Checks: []Check{
			{"header_left_text set exactly when header_left is own", "(header_left IS 'own') = (header_left_text IS NOT NULL)"},
			{"header_title_text set exactly when header_title is own", "(header_title IS 'own') = (header_title_text IS NOT NULL)"},
			// The route opens an address of one part only (Task 5.A3c, owner 2026-12-20): the save refuses another,
			// and the upgrade and every import make one of several parts one (configdoc.OnePartAddress).
			{"a path is one part, as the route opens it", "path NOT GLOB '/*/*'"},
		},
	}, nil
}

// dashboardOverrides are a dashboard's own settings with the same type and limits as the global one
// (design §2.1), each built from its setting's definition.
var dashboardOverrides = []struct{ col, key string }{
	{"status_interval_minutes", settings.KeyStatusCheckIntervalMinutes},
	{"status_timeout_seconds", settings.KeyStatusCheckTimeoutSeconds},
	{"edit_idle_minutes", settings.KeyEditModeIdleTimeoutMinutes},
	{"animated_folder_backgrounds", settings.KeyFoldersAnimatedBackgrounds},
}

// §2.2
func tabsTable() Table {
	cols := []Col{
		length("id", "TEXT PRIMARY KEY", 1, 100), // one id space with the dashboard's tiles and folders
		col("dashboard_id", "TEXT NOT NULL REFERENCES dashboards(id) ON DELETE CASCADE"),
		atLeast("position", "INTEGER NOT NULL", 0),
		noted(col("name", "TEXT NOT NULL"), untitledNote),
	}
	cols = append(cols, lookCols()...)
	cols = append(cols, yesNo("stops_status_checks", "INTEGER NOT NULL DEFAULT 0")) // decision 7
	return Table{Name: "tabs", Cols: cols, Checks: []Check{iconRule, noIconLookRule("tabs")},
		Keys: []string{"UNIQUE (dashboard_id, position)"}} // its index serves reading a dashboard's tabs in order
}

// §2.3: every tile and folder has one parent, a tab or a folder, and a place among its siblings.
func itemsTable() Table {
	cols := []Col{
		length("id", "TEXT PRIMARY KEY", 1, 100),
		noted(choice("kind", "TEXT NOT NULL", ItemKinds),
			"its own kind's row is written in the same save; reading refuses an item without one"),
		col("tab_id", "TEXT REFERENCES tabs(id) ON DELETE CASCADE"),
		noted(col("parent_folder_id", "TEXT REFERENCES folders(item_id) ON DELETE CASCADE"),
			"never itself (rule below); a deeper loop: the save writes the tree nested, and Check database finds one"),
		atLeast("position", "INTEGER NOT NULL", 0),
		between("x", "INTEGER", 0, 47), // the tab's 48-column grid: tab level only
		atLeast("y", "INTEGER", 0),
		choice("size", "TEXT", Sizes), // empty = Medium (decision 5)
		noted(col("name", "TEXT NOT NULL"), untitledNote),
		col("description", "TEXT"),
	}
	cols = append(cols, lookCols()...)
	return Table{Name: "items", Cols: cols,
		Checks: []Check{
			{"exactly one parent, a tab or a folder", "(tab_id IS NULL) <> (parent_folder_id IS NULL)"},
			{"x and y set exactly for an item on a tab", "(tab_id IS NULL) = (x IS NULL) AND (tab_id IS NULL) = (y IS NULL)"},
			iconRule, noIconLookRule("items"),
			// The cheap half of the loop rule (layout review #1): a folder inside itself would belong to no tab.
			{"a folder is never its own parent", "parent_folder_id IS NOT id"},
		},
		// The two order rules' indexes serve reading a tab's or a folder's items in order (no index of
		// their own: owner, 2026-11-28, "Both as recommended").
		Keys: []string{"UNIQUE (tab_id, position)", "UNIQUE (parent_folder_id, position)",
			"UNIQUE (id, kind)"}, // the per-kind tables' key
	}
}

// kindKey is a per-kind table's key into items: the item must exist and be of this kind.
const kindKey = "FOREIGN KEY (item_id, kind) REFERENCES items(id, kind) ON DELETE CASCADE"

func foldersTable() Table {
	return Table{Name: "folders", Cols: []Col{
		col("item_id", "TEXT PRIMARY KEY"),
		always("folder"),
		yesNo("open", "INTEGER NOT NULL"),
		between("open_w", "INTEGER", 1, 48), // a tab-level folder's open box
		atLeast("open_h", "INTEGER", 1),
		choice("content_size", "TEXT", Sizes),
		choice("item_sizing", "TEXT", FolderItemSizings),
		between("max_cols", "INTEGER", 1, 12), // a folder inside a folder only
		between("max_rows", "INTEGER", 1, 12),
		choice("shape", "TEXT", FolderShapes),
		choice("tab_position", "TEXT", FolderTabPositions),
		choice("minimised_icon", "TEXT", FolderMinimisedIcons),
		yesNo("show_title", "INTEGER NOT NULL DEFAULT 1"),
		yesNo("stops_status_checks", "INTEGER NOT NULL DEFAULT 0"),
	},
		Keys: []string{kindKey},
		Checks: []Check{
			{"open_w and open_h set together", "(open_w IS NULL) = (open_h IS NULL)"},
			{"max_cols and max_rows set together", "(max_cols IS NULL) = (max_rows IS NULL)"},
			// Decision 4: a tab position only on a shape with a tab (empty shape = Rounded, no tab).
			{"a tab position only on a shape with a tab",
				"tab_position IS NULL OR (shape IS NOT NULL AND shape IN (" + sqlList(FolderShapesWithTab) + "))"},
			// Decision 4's one size for items that each keep their own is the model's rule only: it is
			// hidden only while the folder has items (owner, 2026-11-28, "Kept while empty"), which a
			// row can't see.
		}}
}

func linkTilesTable() Table {
	return Table{Name: "link_tiles", Cols: []Col{
		col("item_id", "TEXT PRIMARY KEY"),
		always("link"),
		notEmpty("url", "TEXT"), // NULL = no address (owner, 2026-11-29: kept, and found by Check database)
		notEmpty("away_url", "TEXT"),
		choice("open_mode", "TEXT", OpenModes), // empty = a new tab
		yesNo("status_check", "INTEGER NOT NULL DEFAULT 0"),
		// empty = the global
		noted(between("check_timeout_seconds", "INTEGER", 1, configdoc.MaxTileTimeoutSeconds), waitNote),
		notEmpty("check_must_contain", "TEXT"),
	}, Keys: []string{kindKey}}
}

// untitledNote is the note on a tab's, tile's and folder's name (schema review #5b): released data has nameless ones
// (icon-only tiles, notes), shown as configdoc.Untitled; only a dashboard needs a name.
var untitledNote = `blank allowed: shown as "` + configdoc.Untitled("") + `", as in 3.1`

// typedCodes and sentCode are the notes on the two kinds of answer code (schema review #6a): a code the admin types
// follows the released up-codes rule; a code a server sent is kept as sent.
const (
	typedCodes = "typed codes run 100 to 599, as released; a code a server sent may be 100 to 999"
	sentCode   = "a code a server sent: 100 to 999 (typed up codes stop at 599)"
)

// upCodesTable: a link tile's "up" status codes ("200-299, 404") as rows.
func upCodesTable() Table {
	return Table{Name: "link_tile_up_codes", Cols: []Col{
		col("item_id", "TEXT NOT NULL REFERENCES link_tiles(item_id) ON DELETE CASCADE"),
		noted(between("from_code", "INTEGER NOT NULL", 100, configdoc.MaxUpCode), typedCodes),
		between("to_code", "INTEGER NOT NULL", 100, configdoc.MaxUpCode),
	},
		Checks: []Check{{"from_code no more than to_code", "from_code <= to_code"}},
		Keys:   []string{"PRIMARY KEY (item_id, from_code)"}}
}

func noteTilesTable() Table {
	return Table{Name: "note_tiles", Cols: []Col{
		col("item_id", "TEXT PRIMARY KEY"),
		always("note"),
		choice("shape", "TEXT", NoteShapes), // empty = Rounded
		choice("pin", "TEXT", NotePins),
		colour("pin_colour"),
		choice("pin_metal", "TEXT", PinMetals),
		choice("pin_place", "TEXT", NotePinAts),
		yesNo("droops", "INTEGER NOT NULL DEFAULT 0"),
		choice("tape", "TEXT", NoteTapes),
		choice("tail", "TEXT", NoteTails),
		choice("fold", "TEXT", NoteFolds),
		between("wide_w", "INTEGER", 1, 48), // a wide note's own box
		atLeast("wide_h", "INTEGER", 1),
	},
		Keys: []string{kindKey},
		// Decision 4: a value only where the note's shape uses it.
		Checks: []Check{
			{"wide_w and wide_h set together", "(wide_w IS NULL) = (wide_h IS NULL)"},
			{"a pin, its colour, metal and place, and a droop only on a pinned note",
				"shape IS 'pinned' OR (pin IS NULL AND pin_colour IS NULL AND pin_metal IS NULL AND pin_place IS NULL AND droops = 0)"},
			// Empty is the default place (centre), so it allows no droop either (decision 4).
			{"a droop only with the pin at the left or right", "droops = 0 OR pin_place IS 'left' OR pin_place IS 'right'"},
			{"tape only on a taped note", "shape IS 'taped' OR tape IS NULL"},
			{"a tail only on a speech or thought bubble", "shape IS 'speech' OR shape IS 'thought' OR tail IS NULL"},
			{"a fold only on a sticky note", "shape IS 'sticky' OR fold IS NULL"},
		}}
}

func scriptTilesTable() Table {
	return Table{Name: "script_tiles", Cols: []Col{
		col("item_id", "TEXT PRIMARY KEY"),
		always("script"),
		noted(col("helper_id", "TEXT NOT NULL REFERENCES helpers(id) ON DELETE RESTRICT"), noIndex),
		custom("script_name", "TEXT NOT NULL", "1 to 200 characters, not only spaces, with no slash or backslash",
			`length(script_name) BETWEEN 1 AND 200 AND length(trim(script_name)) > 0 AND instr(script_name, '/') = 0 AND instr(script_name, '\') = 0`),
		yesNo("show_output", "INTEGER NOT NULL DEFAULT 1"),
		choice("when_clicked", "TEXT NOT NULL DEFAULT 'run'", WhenClicked),
		between("stop_after_minutes", "INTEGER", 1, 10080), // empty = never
		yesNo("signed_in_only", "INTEGER NOT NULL DEFAULT 1"),
	}, Keys: []string{kindKey}}
}

// §2.4
func pictureFilesTable() Table {
	return Table{Name: "picture_files", Cols: []Col{
		custom("sha256", "TEXT PRIMARY KEY", "64 lower-case hex digits", "length(sha256) = 64 AND sha256 NOT GLOB '*[^0-9a-f]*'"),
		choice("media_type", "TEXT NOT NULL", PictureMediaTypes),
		atLeast("bytes", "INTEGER NOT NULL", 1),
		moment("added_at", "INTEGER NOT NULL"),
	}}
}

// addedBy is how a picture of yours came in (origins: PictureOrigins for icons, BackgroundOrigins for
// backgrounds); empty on a built-in. Backgrounds have it too: one of yours comes in two ways today, an
// upload and From address or the copy of one at another website (api/pictures_tables.go); never by Discovery.
func addedBy(origins []string) Col { return choice("added_by", "TEXT", origins) }

// originRule keeps built-in vs yours one fact (F2/F3): an origin exactly on a picture of yours.
var originRule = Check{"a built-in has no origin; yours always has one", "(added_by IS NULL) = (builtin_key IS NOT NULL)"}

func iconsTable() Table {
	return Table{Name: "icons", Cols: []Col{
		col("id", "INTEGER PRIMARY KEY"),
		// R1 (owner 2026-12-16): no HOPS key holds a slash or backslash, so the database itself refuses a web address
		// here, as backgrounds' preset: rule does.
		noted(custom("builtin_key", "TEXT UNIQUE", "a set and a name, with no slash or backslash, e.g. mdi:home",
			`builtin_key GLOB '?*:?*' AND builtin_key NOT GLOB '*[/\]*'`),
			"never a web address: every picture HOPS shows is its own copy"),
		col("picture_sha256", "TEXT UNIQUE REFERENCES picture_files(sha256) ON DELETE RESTRICT"),
		notBlank("name", "TEXT"), // empty on a built-in = HOPS's name
		// empty on a built-in = HOPS's
		noted(col("category_id", "INTEGER REFERENCES icon_categories(id) ON DELETE RESTRICT"), iconCategoryCycle),
		addedBy(PictureOrigins),
		moment("added_at", "INTEGER NOT NULL"),
	},
		Checks: []Check{
			{"a built-in or a picture of yours, never both or neither", "(builtin_key IS NULL) <> (picture_sha256 IS NULL)"},
			originRule,
			{"yours always has a name and a category", "picture_sha256 IS NULL OR (name IS NOT NULL AND category_id IS NOT NULL)"},
		}}
}

func backgroundsTable() Table {
	return Table{Name: "backgrounds", Cols: []Col{
		col("id", "INTEGER PRIMARY KEY"),
		custom("builtin_key", "TEXT UNIQUE", "preset: and a name", "builtin_key GLOB 'preset:?*'"),
		col("picture_sha256", "TEXT UNIQUE REFERENCES picture_files(sha256) ON DELETE RESTRICT"),
		notBlank("name", "TEXT"),
		col("category_id", "INTEGER REFERENCES background_categories(id) ON DELETE RESTRICT"),
		addedBy(BackgroundOrigins),
		moment("added_at", "INTEGER NOT NULL"),
	},
		Checks: []Check{
			{"a built-in or a picture of yours, never both or neither", "(builtin_key IS NULL) <> (picture_sha256 IS NULL)"},
			originRule,
			{"yours always has a name and a category", "picture_sha256 IS NULL OR (name IS NOT NULL AND category_id IS NOT NULL)"},
		}}
}

// iconCategoryCycle is the note on both sides of the one RESTRICT cycle (schema review #4): an icon's category, and
// an icon category's icon. Delete category moves what is in it first, and Delete icon clears its uses first, so
// neither delete meets the RESTRICT.
const iconCategoryCycle = "RESTRICT both ways with icon_categories.icon_id: a delete moves or clears first"

// waitNote is the note on a tile's own wait (schema review #7): the same limit as the dashboard's and the global one.
var waitNote = "1 to " + strconv.Itoa(configdoc.MaxTileTimeoutSeconds) + " seconds, the same limit as the dashboard's and the global wait"

// CategoryLists names the three category tables (decision 15): the same shape, one definition.
var CategoryLists = []string{IconCategories, BackgroundCategories, DiscoveryCategories}

// categoryTables is the one category definition (decision 15), made once for each list.
func categoryTables() []Table {
	out := make([]Table, 0, len(CategoryLists))
	for _, name := range CategoryLists {
		cols := []Col{
			col("id", "INTEGER PRIMARY KEY"),
			// a built-in you changed or use; empty = yours
			noted(col("builtin_key", "TEXT UNIQUE"), "a key from HOPS's own list, written only for a key HOPS knows: no shape rule"),
			notBlank("name", "TEXT"),
		}
		icon := iconCols()
		if name == IconCategories {
			icon[1].Note = "RESTRICT both ways with icons.category_id: a delete moves or clears first; no index on purpose"
		}
		cols = append(cols, icon...)
		cols = append(cols, atLeast("position", "INTEGER UNIQUE", 0)) // yours only; built-ins keep HOPS's order
		out = append(out, Table{Name: name, Note: "one definition for all 3 category lists, so each foreign key points at its own list",
			Cols: cols, Checks: []Check{
				iconRule,
				{"yours always has a name and a place", "builtin_key IS NOT NULL OR (name IS NOT NULL AND position IS NOT NULL)"},
			}})
	}
	return out
}

// §2.5: no row = what's behind; one row = this level's own background.
func backgroundChoicesTable() Table {
	return Table{Name: "background_choices", Cols: []Col{
		col("id", "INTEGER PRIMARY KEY"),
		col("dashboard_id", "TEXT UNIQUE REFERENCES dashboards(id) ON DELETE CASCADE"),
		col("tab_id", "TEXT UNIQUE REFERENCES tabs(id) ON DELETE CASCADE"),
		col("folder_id", "TEXT UNIQUE REFERENCES folders(item_id) ON DELETE CASCADE"),
		noted(choice("kind", "TEXT NOT NULL", BackgroundKinds),
			"a slideshow's pictures are rows in slideshow_pictures; the save refuses a slideshow with none"),
		colour("colour"),
		noted(col("picture_id", "INTEGER REFERENCES backgrounds(id) ON DELETE RESTRICT"), noIndex),
		opacity("opacity"),
		choice("fit", "TEXT", BackgroundFits),
		noted(opacity("overlay_opacity"), "overlay and blur are allowed on a colour background too (owner ruling 2026-11-30)"),
		between("overlay_blur", "INTEGER", 0, 20),
		atLeast("slide_seconds", "INTEGER", 1),
		choice("transition", "TEXT", BackgroundTransitions),
		between("transition_seconds", "REAL", 0.5, 5),
	},
		Checks: []Check{
			{"exactly one of a dashboard, a tab or a folder",
				"(dashboard_id IS NOT NULL) + (tab_id IS NOT NULL) + (folder_id IS NOT NULL) = 1"},
			{"colour set exactly for a colour background", "(kind = 'colour') = (colour IS NOT NULL)"},
			{"picture_id set exactly for a picture background", "(kind = 'picture') = (picture_id IS NOT NULL)"},
			// A colour background keeps its overlay: it showed (owner, 2026-11-30: "Allow it, with sliders").
			{"no fit on a colour background", "kind <> 'colour' OR fit IS NULL"},
			{"slide time and transition only on a slideshow",
				"kind = 'slideshow' OR (slide_seconds IS NULL AND transition IS NULL AND transition_seconds IS NULL)"},
			// A folder's colour is its own Colour (items.colour): the save refuses a colour background on a folder
			// (check.go), and the upgrade and every import turn an old one into the folder's Colour (convert.go).
			{"a folder's background is never a colour", "folder_id IS NULL OR kind <> 'colour'"},
		}}
}

func slideshowPicturesTable() Table {
	return Table{Name: "slideshow_pictures", Cols: []Col{
		col("choice_id", "INTEGER NOT NULL REFERENCES background_choices(id) ON DELETE CASCADE"),
		between("position", "INTEGER NOT NULL", 0, 199), // at most 200 backgrounds
		noted(col("picture_id", "INTEGER NOT NULL REFERENCES backgrounds(id) ON DELETE RESTRICT"), noIndex),
	}, Keys: []string{"PRIMARY KEY (choice_id, position)"}}
}

// §2.6: left out of backups (decision 10). Only the outcome is stored; up or down is worked out from it
// ('ok' is up), so the two can't disagree (owner, 2026-11-28: "Store only the outcome").
func tileStatusTable() Table {
	return Table{Name: "tile_status", Cols: []Col{
		col("item_id", "TEXT PRIMARY KEY REFERENCES link_tiles(item_id) ON DELETE CASCADE"),
		moment("checked_at", "INTEGER NOT NULL"),
		atLeast("response_ms", "INTEGER", 0),
		choice("outcome", "TEXT NOT NULL", StatusOutcomes),
		// A code a server sent: any three digits, as the scan tables keep them (a typed up-code range is 100 to 599).
		noted(between("http_code", "INTEGER", 100, 999), sentCode),
		moment("failing_since_at", "INTEGER"), // empty while it isn't failing
		// sent_to: the address the tile's own address sent the check on to (a redirect), where the connection then
		// failed, so the reason names the place that doesn't answer, never the tile's own address (Task 5.A8b, W2).
		noted(length("sent_to", "TEXT", 1, StatusSentToMaxChars), "a server's redirect, kept as sent"),
	},
		Checks: []Check{
			{"failing_since_at only while the check fails", "failing_since_at IS NULL OR outcome <> 'ok'"},
			{"sent_to only on a connection that failed where a redirect sent it", "sent_to IS NULL OR outcome IN ('timeout', 'refused', 'reset', 'unreachable', 'name', 'name-lookup', 'read-failed', 'unknown')"},
			{"an HTTP code only when the outcome is ok or code", "http_code IS NULL OR outcome IN ('ok', 'code')"},
			{"an HTTP code always with the outcome code", "outcome <> 'code' OR http_code IS NOT NULL"},
		}}
}

func trustedProxiesTable() Table {
	return Table{Name: "trusted_proxies", Cols: []Col{noted(length("cidr", "TEXT PRIMARY KEY", settings.ProxyRangeMinChars, settings.ProxyRangeMaxChars),
		"only its length here: the setting checks each range before the list is saved")}}
}

// hostNamesTable: Other names for HOPS (Task 5.A5c), one row each, as the trusted proxies are.
func hostNamesTable() Table {
	return Table{Name: "host_names", Cols: []Col{noted(length("name", "TEXT PRIMARY KEY", settings.HostNameMinChars, settings.HostNameMaxChars),
		"only its length here: the setting checks each name before the list is saved")}}
}

func syslogCertificatesTable() Table {
	return Table{Name: "syslog_certificates", Cols: []Col{
		atLeast("position", "INTEGER PRIMARY KEY", 0),
		custom("pem", "TEXT NOT NULL", "a certificate, from -----BEGIN CERTIFICATE-----", "pem GLOB '-----BEGIN CERTIFICATE-----*'"),
	}}
}

// §2.8: carried across a restore.
func backupsTable() Table {
	return Table{Name: "backups", Cols: []Col{
		col("id", "INTEGER PRIMARY KEY"),
		custom("file_name", "TEXT NOT NULL UNIQUE", "hops-backup-<time>.db.gz or .db",
			"file_name GLOB 'hops-backup-*.db.gz' OR file_name GLOB 'hops-backup-*.db'"),
		moment("made_at", "INTEGER NOT NULL"), // when the data was backed up
		moment("added_at", "INTEGER"),         // a backup added from a file only
		choice("reason", "TEXT NOT NULL", BackupReasons),
		notEmpty("upgrade_to", "TEXT"), // the release a before-upgrade backup was for
		// before_change: the change an automatic backup came before, in plain words and HOPS's on-screen names, as
		// Settings › Backups shows it after "Before " (saving "My Lab"; deleting the icon "router"). Task 5.A8b, owner
		// 2026-12-22: "yes to backup labels". Empty on a backup made before 3.2 (the upgrade's), which show as before.
		// An added backup keeps the label its file carried.
		length("before_change", "TEXT", 1, BackupChangeMaxChars),
		yesNo("pinned", "INTEGER NOT NULL"),
		yesNo("made_without_check", "INTEGER NOT NULL DEFAULT 0"),
		// made_at_unknown: an added backup whose file didn't say when it was made; made_at is then when it was
		// added, and the list and the clean-up count it as the oldest (never among the newest).
		yesNo("made_at_unknown", "INTEGER NOT NULL DEFAULT 0"),
		moment("damaged_at", "INTEGER"), // empty = not found damaged
		col("damage_detail", "TEXT"),
		atLeast("bytes", "INTEGER NOT NULL", 1),
		// content_sha256: what the backup holds (ContentPrint), filled when it is made or added; Add a backup from a
		// file refuses a file whose content a listed backup has (owner 2026-12-05). The upgrade from an older
		// release takes it for each old backup (phase 3.6b); one it couldn't read has its file's fingerprint, marked damaged.
		custom("content_sha256", "TEXT NOT NULL", "64 lower-case hex digits", "length(content_sha256) = 64 AND content_sha256 NOT GLOB '*[^0-9a-f]*'"),
		// The pictures this backup needs: a set that backups needing the same pictures share (backup_picture_sets).
		col("picture_set_id", "INTEGER NOT NULL REFERENCES backup_picture_sets(id) ON DELETE RESTRICT"),
	},
		// A set's backups (a set is deleted once no backup uses it; the key check of a set's delete reads it).
		Indexes: []string{"CREATE INDEX backups_by_picture_set ON backups(picture_set_id)"},
		Checks: []Check{
			{"upgrade_to only on a before-upgrade backup", "upgrade_to IS NULL OR reason = 'before-upgrade'"},
			{"before_change only on a backup before a change, or one added from a file", "before_change IS NULL OR reason IN ('before-save', 'added')"},
			{"added_at set exactly for an added backup", "(reason = 'added') = (added_at IS NOT NULL)"},
			{"made_at_unknown only on an added backup", "made_at_unknown = 0 OR reason = 'added'"},
			{"damaged_at and damage_detail set together", "(damaged_at IS NULL) = (damage_detail IS NULL)"},
		}}
}

// backupPictureSetsTable: the sets of pictures backups need (Task 5.A7b, owner 2026-12-21: "2 - yes, fix it"). A backup
// needing exactly the pictures the newest backup needs shares its set, so backups of the same pictures record them
// once (backups × pictures rows grew every save before). A set goes when no backup uses it (dropUnusedPictureSets).
func backupPictureSetsTable() Table {
	return Table{Name: "backup_picture_sets", Cols: []Col{col("id", "INTEGER PRIMARY KEY")}}
}

// backupSetPicturesTable: the pictures in each set, so a picture stays while any backup needs it (the sweep).
func backupSetPicturesTable() Table {
	return Table{Name: "backup_set_pictures", Cols: []Col{
		col("set_id", "INTEGER NOT NULL REFERENCES backup_picture_sets(id) ON DELETE CASCADE"),
		col("picture_sha256", "TEXT NOT NULL REFERENCES picture_files(sha256) ON DELETE RESTRICT"),
	}, Keys: []string{"PRIMARY KEY (set_id, picture_sha256)"},
		// A picture's sets (layout review #7): a delete from picture_files checks this table by the picture, and
		// Check database and the backup reuse count look one up by it; the key above leads with the set.
		Indexes: []string{"CREATE INDEX backup_set_pictures_by_picture ON backup_set_pictures(picture_sha256)"}}
}

// backupPictureNamesTable: for a backup an older HOPS made, which of its pictures each old picture address named
// ("icons/router.png" → the picture it used), from that release's record, written at the upgrade (Task R3.6b, the
// controller's ruling on S9: no names are written into the user's backup files). Restoring it, or downloading it, writes
// these into HOPS's own unpacked copy for the one-off conversion to read.
func backupPictureNamesTable() Table {
	return Table{Name: "backup_picture_names", Cols: []Col{
		col("backup_id", "INTEGER NOT NULL REFERENCES backups(id) ON DELETE CASCADE"),
		notBlank("path", "TEXT NOT NULL"),
		// The picture's fingerprint as the record named it; it may not be in HOPS's pictures folder (restoring the
		// backup then lists it as missing, as the upgrade's listing already says).
		noted(custom("picture_sha256", "TEXT NOT NULL", "64 lower-case hex digits", "length(picture_sha256) = 64 AND picture_sha256 NOT GLOB '*[^0-9a-f]*'"),
			"no foreign key: it may name a picture not in HOPS, which a restore lists as missing"),
	}, Keys: []string{"PRIMARY KEY (backup_id, path)"}}
}

func dbHealthTable() Table {
	return Table{Name: "db_health", Cols: []Col{
		oneRow(),
		moment("last_full_check_at", "INTEGER"),
		choice("last_full_check", "TEXT", HealthChecks),
		moment("damaged_at", "INTEGER"), // empty = not known to be damaged
		choice("damaged_found_by", "TEXT", DamageFoundBy),
		col("damage_detail", "TEXT"),
	},
		Checks: []Check{
			{"last_full_check_at and last_full_check set together", "(last_full_check_at IS NULL) = (last_full_check IS NULL)"},
			{"when, how and what damage was found set together",
				"(damaged_at IS NULL) = (damaged_found_by IS NULL) AND (damaged_at IS NULL) = (damage_detail IS NULL)"},
		}}
}

// §2.9: a notice is a fact; its words come from code. Its kinds are checked by HOPS's code, not a
// CHECK list (decision 12).
func noticesTable() Table {
	return Table{Name: "notices", Cols: []Col{
		col("id", "INTEGER PRIMARY KEY"),
		custom("kind", "TEXT NOT NULL", "a kind HOPS's code names, starting with a lower-case letter", "kind GLOB '[a-z]*'"),
		col("subject", "TEXT"),
		moment("raised_at", "INTEGER NOT NULL"),
		atLeast("count", "INTEGER", 1),
		moment("about_at", "INTEGER"),
		// detail: the technical side of the restore's own notices, read back to write it to HOPS's log once the restore
		// is in place (detailReadLater, logRestored); never shown, and empty for every other kind.
		col("detail", "TEXT"),
	},
		// One notice per kind and subject, "no subject" counted as one: SQL's UNIQUE (kind, subject) lets in any
		// number of rows with no subject (owner/controller, 2026-11-28, phase 1.6 Q3), so this index is the one rule
		// (a plain UNIQUE beside it added none; schema batch #13). It also serves finding a notice by kind.
		Indexes: []string{"CREATE UNIQUE INDEX notices_one_per_kind_subject ON notices(kind, ifnull(subject, ''))"}}
}

func noticeItemsTable() Table {
	return Table{Name: "notice_items", Cols: []Col{
		col("notice_id", "INTEGER NOT NULL REFERENCES notices(id) ON DELETE CASCADE"),
		atLeast("position", "INTEGER NOT NULL", 0),
		col("subject", "TEXT NOT NULL"),
		// What is true of the subject: a fact the notice's kind words (batch-2 review C7; decision 12, checked by
		// HOPS's code). The words come from code when shown, never stored.
		custom("kind", "TEXT NOT NULL", "a fact HOPS's code names, starting with a lower-case letter", "kind GLOB '[a-z]*'"),
		col("detail", "TEXT"), // raw technical detail: written to HOPS's log (a restore's, once it is in place), never shown
	}, Keys: []string{"PRIMARY KEY (notice_id, position)"}}
}

// upgradeChangesTable: the upgrade's listing (design §5.3; phase 2.4, controller's ruling NC1), one typed fact
// per line, worded by HOPS's code when shown (WordsFor), never a stored sentence and never JSON. The place's
// names are kept as they were at the upgrade (phase 2.1: a later rename doesn't change history).
func upgradeChangesTable() Table {
	value := func(name string) []Col {
		return []Col{
			// A documented exception to typed columns: the value as text in one canonical, language-free form
			// (upgrade_changes.go), whatever its type was; its kind, beside it, says how to read it back, and the
			// table's CHECKs hold each kind to its form.
			noted(col(name+"_value", "TEXT"), "written by HOPS only, in one form; its kind's rule is a light check of that form"),
			choice(name+"_kind", "TEXT", ValueKinds),
		}
	}
	cols := []Col{
		col("notice_id", "INTEGER NOT NULL REFERENCES notices(id) ON DELETE CASCADE"),
		atLeast("seq", "INTEGER NOT NULL", 0),
		choice("kind", "TEXT NOT NULL", ChangeKinds),
		choice("place_kind", "TEXT", PlaceKinds()), // empty = the whole data
		col("place_id", "TEXT"),                    // the thing's inner reference (HOPS's log only)
		col("place_name", "TEXT"),                  // its name as it was at the upgrade
		col("place_dashboard", "TEXT"),
		col("place_tab", "TEXT"),
		col("place_folder", "TEXT"),
		choice("place_part", "TEXT", PlaceParts),
		col("field", "TEXT"), // the old data's name for the value
		choice("reason", "TEXT", ChangeReasons()),
		choice("shows_now", "TEXT", ShowsNowChoices), // what shows in place of a removed picture
	}
	cols = append(cols, value("old")...)
	cols = append(cols, value("new")...)
	cols = append(cols, atLeast("count", "INTEGER", 1),
		col("detail", "TEXT"),                            // the raw technical cause (an error's own words), HOPS's log only
		yesNo("shortened", "INTEGER NOT NULL DEFAULT 0"), // a value too long to keep whole kept its start
		moment("about_at", "INTEGER"))                    // a moment the line names (a backup's made-at; review L16); empty = none
	return Table{Name: "upgrade_changes", Cols: cols, Keys: []string{"PRIMARY KEY (notice_id, seq)"},
		Checks: append(valueChecks("old"), valueChecks("new")...)}
}

// upgradeChangeMovedTable: what a folder made bigger pushed down to make room (a folder-grown line's Moved), each
// named on that line, never moved without being listed (Task R3.6b). Its name as it was at the upgrade; its new
// place and inner reference for Details.
func upgradeChangeMovedTable() Table {
	return Table{Name: "upgrade_change_moved", Cols: []Col{
		col("notice_id", "INTEGER NOT NULL"),
		col("seq", "INTEGER NOT NULL"),
		atLeast("position", "INTEGER NOT NULL", 0),
		col("item_id", "TEXT"),
		col("name", "TEXT NOT NULL"),
		choice("kind", "TEXT NOT NULL", ItemKinds), // the line names it by its kind (review L9)
		atLeast("x", "INTEGER NOT NULL", 0),
		atLeast("y", "INTEGER NOT NULL", 0),
	}, Keys: []string{
		"FOREIGN KEY (notice_id, seq) REFERENCES upgrade_changes(notice_id, seq) ON DELETE CASCADE",
		"PRIMARY KEY (notice_id, seq, position)",
	}}
}

func onceDoneTable() Table {
	return Table{Name: "once_done", Cols: []Col{
		notEmpty("name", "TEXT PRIMARY KEY"),
		moment("done_at", "INTEGER NOT NULL"),
	}}
}

// §2.10
func dataFactsTable() Table {
	return Table{Name: "data_facts", Cols: []Col{
		oneRow(),
		notEmpty("last_run_version", "TEXT NOT NULL"),
		moment("status_tracking_since_at", "INTEGER NOT NULL"),
	}}
}

func adminTable() Table {
	return Table{Name: "admin", Cols: []Col{
		oneRow(),
		notEmpty("username", "TEXT NOT NULL"),
		notEmpty("password_hash", "TEXT NOT NULL"),
		yesNo("must_change_password", "INTEGER NOT NULL"),
	}}
}

func sessionsTable() Table {
	return Table{Name: "sessions", Cols: []Col{
		col("token_hash", "BLOB PRIMARY KEY"),
		moment("created_at", "INTEGER NOT NULL"),
		moment("last_used_at", "INTEGER NOT NULL"),
		moment("expires_at", "INTEGER NOT NULL"),
	}, Indexes: []string{"CREATE INDEX sessions_by_expiry ON sessions(expires_at)"}}
}

func serverSecretsTable() Table {
	return Table{Name: "server_secrets", Cols: []Col{
		col("name", "TEXT PRIMARY KEY"),
		col("value", "BLOB NOT NULL"),
		moment("created_at", "INTEGER NOT NULL"),
	}}
}

func versionCheckTable() Table {
	return Table{Name: "version_check", Cols: []Col{
		oneRow(),
		moment("last_try_at", "INTEGER NOT NULL"),
		choice("last_try", "TEXT NOT NULL", VersionTries),
		// failure_detail: the plain words the update check shows for its last failed try (updatecheck's ErrText…, never
		// a raw error), read back by ReadVersionCheck.
		col("failure_detail", "TEXT"),
		col("latest_version", "TEXT"), // from the last check that worked
		col("latest_url", "TEXT"),
		moment("latest_known_at", "INTEGER"),
	},
		Checks: []Check{
			{"failure_detail set exactly when the last try failed", "(last_try = 'failed') = (failure_detail IS NOT NULL)"},
			{"latest_version and latest_known_at set together", "(latest_version IS NULL) = (latest_known_at IS NULL)"},
			{"latest_version and latest_url set together", "(latest_version IS NULL) = (latest_url IS NULL)"},
		}}
}

// §2.12
func helpersTable() Table {
	return Table{Name: "helpers", Cols: []Col{
		length("id", "TEXT PRIMARY KEY", 1, 64),
		notBlank("name", "TEXT NOT NULL"),
		col("secret_hash", "BLOB NOT NULL"),
		// added_at: its first pairing, never changed; paired_at moves on whenever it pairs again under the
		// same id (owner, 2026-11-28: "Keep "added" (Recommended)": the page's "added <day>" and its
		// same-name note go by it).
		moment("added_at", "INTEGER NOT NULL"),
		moment("paired_at", "INTEGER NOT NULL"),
		// last_seen_at: when its link last opened or closed (owner, 2026-11-28: "Keep "last seen"
		// (Recommended)"); empty = has never connected.
		moment("last_seen_at", "INTEGER"),
		moment("last_hello_at", "INTEGER"), // empty = has never said hello
		atLeast("hello_protocol", "INTEGER", 1),
		col("hello_os", "TEXT"),
		col("hello_arch", "TEXT"),
		col("hello_version", "TEXT"),
		col("hello_account", "TEXT"),
		// Set when HOPS changed the name or that fact to keep it (too long, or unreadable bytes replaced), so the
		// page says so (R2); cleared by a rename, or by a later pairing or hello whose value fits (controller,
		// 2026-11-28). One field per fact (F3).
		yesNo("name_shortened", "INTEGER NOT NULL DEFAULT 0"),
		yesNo("os_shortened", "INTEGER NOT NULL DEFAULT 0"),
		yesNo("arch_shortened", "INTEGER NOT NULL DEFAULT 0"),
		yesNo("version_shortened", "INTEGER NOT NULL DEFAULT 0"),
		yesNo("account_shortened", "INTEGER NOT NULL DEFAULT 0"),
		// When its helper told HOPS it was being uninstalled; empty = it hasn't, or it has connected since (Task
		// 5.B1b, W3).
		moment("uninstalled_at", "INTEGER"),
	},
		Checks: []Check{
			{"last_hello_at and hello_protocol set together", "(last_hello_at IS NULL) = (hello_protocol IS NULL)"},
			{"a helper that said hello has connected", "last_hello_at IS NULL OR last_seen_at IS NOT NULL"},
			{"an uninstalled helper has connected", "uninstalled_at IS NULL OR last_seen_at IS NOT NULL"},
		}}
}

func helperCodesTable() Table {
	return Table{Name: "helper_codes", Cols: []Col{
		col("hash", "BLOB PRIMARY KEY"),
		moment("expires_at", "INTEGER NOT NULL"),
		moment("used_at", "INTEGER"), // empty = not used
	}}
}

func helperMoveKeysTable() Table {
	return Table{Name: "helper_move_keys", Cols: []Col{
		col("helper_id", "TEXT PRIMARY KEY REFERENCES helpers(id) ON DELETE CASCADE"),
		col("public_key", "BLOB NOT NULL"),
	}}
}

// §2.13: carried across a restore (decision 10).
func pictureRemovalsTable() Table {
	return Table{Name: "picture_removals", Cols: []Col{
		col("id", "INTEGER PRIMARY KEY"),
		moment("happened_at", "INTEGER NOT NULL"),
		choice("event", "TEXT NOT NULL", RemovalEvents),
		col("file_name", "TEXT"), // an import's file
		atLeast("copied_icons", "INTEGER NOT NULL", 0),
		atLeast("copied_backgrounds", "INTEGER NOT NULL", 0),
	},
		Checks: []Check{{"file_name set exactly for an import", "(event = 'import') = (file_name IS NOT NULL)"}}}
}

func removedPicturesTable() Table {
	return Table{Name: "removed_pictures", Cols: []Col{
		col("removal_id", "INTEGER NOT NULL REFERENCES picture_removals(id) ON DELETE CASCADE"),
		atLeast("position", "INTEGER NOT NULL", 0),
		choice("kind", "TEXT NOT NULL", PictureKinds),
		col("address", "TEXT NOT NULL"), // the outside address, or the missing file's name
		choice("reason", "TEXT NOT NULL", RemovalReasons),
	}, Keys: []string{"PRIMARY KEY (removal_id, position)"}}
}

// removedPictureUsesTable: where a removed picture was used, as it was then, and which thing that was (owner,
// 2026-12-10: the list keeps Locate for a place still there). The ids have no foreign key: a record outlives its place,
// and the list reads each against today's data (RemovalsNow).
func removedPictureUsesTable() Table {
	return Table{Name: "removed_picture_uses", Cols: []Col{
		col("removal_id", "INTEGER NOT NULL"),
		col("position", "INTEGER NOT NULL"),
		atLeast("use_no", "INTEGER NOT NULL", 0),
		col("dashboard", "TEXT NOT NULL"),
		col("place", "TEXT NOT NULL"), // made from names at the time
		// The thing it was: a dashboard, a tab, or a tile or folder (its own id; empty = none of these).
		noted(col("dashboard_id", "TEXT"), "these ids have no foreign key: hints for Locate, read against today's data"),
		col("tab_id", "TEXT"),
		col("item_id", "TEXT"),
		// Or a row on a Settings page (an icon category, a background category, a detector).
		choice("row_table", "TEXT", removedUseRows),
		noted(col("row_id", "INTEGER"), "no foreign key: a hint for Locate, read against today's data"),
	}, Checks: []Check{
		{"at most one thing", "(dashboard_id IS NOT NULL) + (tab_id IS NOT NULL) + (item_id IS NOT NULL) + (row_id IS NOT NULL) <= 1"},
		{"row_table and row_id set together", "(row_table IS NULL) = (row_id IS NULL)"},
	}, Keys: []string{
		"FOREIGN KEY (removal_id, position) REFERENCES removed_pictures(removal_id, position) ON DELETE CASCADE",
		"PRIMARY KEY (removal_id, position, use_no)",
	}}
}
