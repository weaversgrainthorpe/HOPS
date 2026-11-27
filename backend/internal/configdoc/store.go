package configdoc

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Querier is satisfied by *sql.DB and *sql.Tx.
type Querier interface{ QueryRow(string, ...any) *sql.Row }

// Execer is satisfied by *sql.DB and *sql.Tx.
type Execer interface {
	Exec(string, ...any) (sql.Result, error)
}

// Load reads the stored config document. It returns ErrNotV3 if the stored
// document is not schemaVersion 3, and wraps JSON errors.
func Load(q Querier) (Obj, error) {
	var raw string
	if err := q.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&raw); err != nil {
		return nil, fmt.Errorf("configdoc: read config row: %w", err)
	}
	var doc Obj
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, fmt.Errorf("configdoc: stored config is not valid JSON: %w", err)
	}
	if !IsV3(doc) {
		return nil, ErrNotV3
	}
	return doc, nil
}

// Save stamps schemaVersion=3 on doc and writes the config row.
func Save(e Execer, doc Obj) error {
	doc["schemaVersion"] = SchemaVersion
	b, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("configdoc: marshal config: %w", err)
	}
	if _, err := e.Exec(
		"INSERT OR REPLACE INTO config (id, data, updated_at) VALUES (1, ?, "+hopstime.SQLNow+")",
		string(b),
	); err != nil {
		return fmt.Errorf("configdoc: write config row: %w", err)
	}
	return nil
}

// MigrationResult describes what MigrateOnStartup did.
type MigrationResult struct {
	Migrated bool     // true if a v2 doc was converted this start
	Failed   bool     // true if the stored doc could not be migrated
	Kind     string   // why it failed: one of the MigrationFail* kinds
	Detail   string   // human-readable failure reason
	Renames  []Rename // duplicate ids renamed by this start's migration
	// SizeChanges are v2 tiles whose unknown size this start set to Medium
	//; the router shows them as a one-time notice.
	SizeChanges []SizeChange
	// V2Globals are the HOPS 2 app-wide settings (not at their default)
	// that HOPS 3 does not use; the router shows them as a one-time notice.
	V2Globals []V2Global
	// LayoutUpgraded is true if a layoutVersion 2 document (3.0.x, 3.1.x) was
	// converted to this build's layout this start; LayoutUpgrade says what
	// that changed.
	LayoutUpgraded bool
	LayoutUpgrade  LayoutUpgrade
}

// Why a migration failed, so the page can say what will actually help.
const (
	// MigrationFailConvert: the v2 data could not be converted; it is untouched
	// and the pre-v3 backup holds a full copy of it.
	MigrationFailConvert = "convert"
	// MigrationFailBackup: the pre-v3 backup could not be taken, so nothing was
	// converted; the v2 data is untouched but there is no new copy of it.
	MigrationFailBackup = "backup"
	// MigrationFailLayout: the stored data is pre-release v3, which has no
	// update path.
	MigrationFailLayout = "layout"
	// MigrationFailCorrupt: the stored config can't be read at all (not valid
	// JSON), so it is not known to be v2 and no pre-v3 backup was taken.
	MigrationFailCorrupt = "corrupt"
	// MigrationFailLayoutUpgrade: a 3.0/3.1 layout (layoutVersion 2) could
	// not be converted to this build's layout, or the result did not verify;
	// nothing was written and the pre-3.2-upgrade backup holds a copy.
	MigrationFailLayoutUpgrade = "layout-upgrade"
	// MigrationFailLayoutUpgradeBackup: the pre-3.2-upgrade backup could not
	// be taken, so nothing was converted; the data is untouched but there is
	// no new copy of it (the page must not claim one).
	MigrationFailLayoutUpgradeBackup = "layout-upgrade-backup"
)

// The reasons MigrateWithBackup passes to its backup callback: the names of
// the protected copies taken before a one-way conversion (the database
// package's PreV3MigrationReason and PreLayoutUpgradeReason are these).
const (
	BackupReasonPreV3Migration   = "pre-v3-migration"
	BackupReasonPreLayoutUpgrade = "pre-3.2-upgrade"
)

// MigrateOnStartup converts a stored v2 document to v3. If the stored
// document is already v3 it does nothing. Otherwise, in one transaction, it
// migrates (renaming duplicate ids), verifies against the renames, archives
// the raw row with the renames as notes, clears status rows of renamed tiles
// and saves; each rename is logged at WARN after the commit. Any problem with the
// document rolls everything back (archive included) and is reported as
// Failed with a Detail; only DB-level errors are returned as Go errors.
func MigrateOnStartup(db *sql.DB) (MigrationResult, error) {
	tx, err := db.Begin()
	if err != nil {
		return MigrationResult{}, fmt.Errorf("configdoc: begin migration: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	var raw string
	if err := tx.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&raw); err != nil {
		return MigrationResult{}, fmt.Errorf("configdoc: read config row: %w", err)
	}

	var v2 Obj
	if err := json.Unmarshal([]byte(raw), &v2); err != nil {
		return failed(MigrationFailCorrupt, fmt.Sprintf("stored config is not valid JSON: %v", err)), nil
	}
	if IsV3(v2) {
		return MigrationResult{}, nil
	}

	v3, renames, sizes, lu, err := migrateV2(v2)
	if err != nil {
		return failed(MigrationFailConvert, fmt.Sprintf("conversion failed: %v", err)), nil
	}
	if err := VerifyMigrationFull(v2, v3, renames, sizes); err != nil {
		return failed(MigrationFailConvert, fmt.Sprintf("verification failed: %v", err)), nil
	}

	// The archive row carries the renames so the change is traceable later.
	var notes any // NULL when nothing was renamed
	if len(renames) > 0 {
		b, err := json.Marshal(renames)
		if err != nil {
			return MigrationResult{}, fmt.Errorf("configdoc: encode renames: %w", err)
		}
		notes = string(b)
	}
	if _, err := tx.Exec("INSERT INTO config_archive (schema, data, notes) VALUES (2, ?, ?)", raw, notes); err != nil {
		return MigrationResult{}, fmt.Errorf("configdoc: archive v2 config: %w", err)
	}

	// A cached status under a duplicated tile id may have come from either
	// tile; drop it (and anything under the new id) so neither tile shows a
	// result that is not its own. The next status check refills both.
	for _, r := range renames {
		if r.Kind != "tile" {
			continue
		}
		if _, err := tx.Exec("DELETE FROM status_cache WHERE entry_id IN (?, ?)", r.OldID, r.NewID); err != nil {
			return MigrationResult{}, fmt.Errorf("configdoc: clear status cache for renamed tile %q: %w", r.OldID, err)
		}
	}

	if err := Save(tx, v3); err != nil {
		return MigrationResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return MigrationResult{}, fmt.Errorf("configdoc: commit migration: %w", err)
	}
	slog.Info("config migrated from v2 to v3; original archived", "component", "configdoc", "renamed", len(renames))
	for _, r := range renames {
		slog.Warn("renamed duplicate id during config migration", "component", "configdoc",
			"kind", r.Kind, "dashboard", r.DashboardID, "old_id", r.OldID, "new_id", r.NewID, "path", r.Path)
	}
	for _, sc := range sizes {
		slog.Warn("tile size not recognised during config migration; set to medium", "component", "configdoc",
			"dashboard", sc.DashboardID, "tile", sc.TileID, "name", sc.TileName, "old_size", show(sc.OldSize), "path", sc.Path)
	}
	globals := V2GlobalsNotCarried(v2)
	for _, g := range globals {
		slog.Warn("HOPS 2 setting not carried over during config migration", "component", "configdoc", "setting", g.Setting)
	}
	for _, g := range lu.FoldersGrown {
		slog.Warn("folder made bigger during the migration (below the 3.2 minimum)", "component", "configdoc",
			"dashboard", g.DashboardID, "tab", g.TabID, "folder", g.FolderID, "detail", g.String())
	}
	return MigrationResult{Migrated: true, Renames: renames, SizeChanges: sizes, V2Globals: globals, LayoutUpgrade: lu}, nil
}

func failed(kind, detail string) MigrationResult {
	slog.Error("config v2→v3 migration FAILED; stored config left untouched", "component", "configdoc", "detail", detail)
	return MigrationResult{Failed: true, Kind: kind, Detail: detail}
}

// UpgradeStoredLayout converts a stored layoutVersion 2 document (3.0.x and
// 3.1.x) to this build's layout, in one transaction: it archives the raw row
// (schema 3, notes {"layoutVersion":2}), upgrades it (UpgradeLayout), checks
// the result is exactly the upgrade of the original (VerifyLayoutUpgrade) and
// saves it. Any problem with the document rolls everything back (archive
// included) and is reported as Failed with Kind MigrationFailLayoutUpgrade,
// so the next start tries again; only DB-level errors are returned as Go
// errors. A document already at this build's layout is left alone.
func UpgradeStoredLayout(db *sql.DB) (MigrationResult, error) {
	tx, err := db.Begin()
	if err != nil {
		return MigrationResult{}, fmt.Errorf("configdoc: begin layout upgrade: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	var raw string
	if err := tx.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&raw); err != nil {
		return MigrationResult{}, fmt.Errorf("configdoc: read config row: %w", err)
	}
	var before Obj
	if err := json.Unmarshal([]byte(raw), &before); err != nil {
		return failedLayoutUpgrade(fmt.Sprintf("stored config is not valid JSON: %v", err)), nil
	}
	if !IsV3(before) {
		return failedLayoutUpgrade("stored config is not a HOPS 3 document"), nil
	}
	if n, ok := LayoutVersionOf(before); ok && n == LayoutVersion {
		return MigrationResult{}, nil
	}
	after, up, err := UpgradeLayout(before)
	if err != nil {
		return failedLayoutUpgrade(fmt.Sprintf("layout upgrade failed: %v", err)), nil
	}
	if err := VerifyLayoutUpgrade(before, after); err != nil {
		return failedLayoutUpgrade(fmt.Sprintf("layout upgrade did not verify: %v", err)), nil
	}

	notes, err := json.Marshal(Obj{LayoutVersionKey: before[LayoutVersionKey]})
	if err != nil {
		return MigrationResult{}, fmt.Errorf("configdoc: encode archive notes: %w", err)
	}
	if _, err := tx.Exec("INSERT INTO config_archive (schema, data, notes) VALUES (3, ?, ?)", raw, string(notes)); err != nil {
		return MigrationResult{}, fmt.Errorf("configdoc: archive layout 2 config: %w", err)
	}
	if err := Save(tx, after); err != nil {
		return MigrationResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return MigrationResult{}, fmt.Errorf("configdoc: commit layout upgrade: %w", err)
	}
	slog.Info("config layout upgraded to the finer grid; original archived", "component", "configdoc",
		"from", 2, "to", LayoutVersion, "dashboards", up.Dashboards, "inner_folders_closed", up.InnerFoldersClosed, "legacy_keys_cleared", up.LegacyKeysCleared,
		"folder_text_colors_cleared", up.TextColorsCleared, "folders_grown", len(up.FoldersGrown))
	for _, g := range up.FoldersGrown {
		slog.Warn("folder made bigger during the layout upgrade (below the 3.2 minimum)", "component", "configdoc",
			"dashboard", g.DashboardID, "tab", g.TabID, "folder", g.FolderID, "detail", g.String())
	}
	return MigrationResult{LayoutUpgraded: true, LayoutUpgrade: up}, nil
}

func failedLayoutUpgrade(detail string) MigrationResult {
	slog.Error("config layout upgrade FAILED; stored config left untouched", "component", "configdoc", "detail", detail)
	return MigrationResult{Failed: true, Kind: MigrationFailLayoutUpgrade, Detail: detail}
}

// postBackupFailure reports a database error that struck after the protected
// copy was taken as a visible migration failure. Exiting instead would make a
// supervisor restart the process over and over against the same error.
func postBackupFailure(kind string, err error) MigrationResult {
	detail := fmt.Sprintf("database error while converting: %v", err)
	slog.Error("config conversion hit a database error after the backup; stored config left as it was", "component", "configdoc", "detail", detail)
	return MigrationResult{Failed: true, Kind: kind, Detail: detail}
}

// ConversionBackupReason is the backup reason MigrateWithBackup will ask for
// on this data ("pre-v3-migration" for HOPS 2 data, "pre-3.2-upgrade" for a
// 3.0/3.1 layout), or "" when the stored config needs no conversion or can't
// be read. It only reads, so the safety backup at an upgrade (Task 199) can
// take the conversion's name before anything is changed.
func ConversionBackupReason(q Querier) string {
	doc, err := Load(q)
	if errors.Is(err, ErrNotV3) {
		return BackupReasonPreV3Migration
	}
	if err == nil {
		if n, ok := LayoutVersionOf(doc); ok && n == UpgradesFromLayoutVersion {
			return BackupReasonPreLayoutUpgrade
		}
	}
	return ""
}

// MigrateWithBackup brings the stored document to this build's form, taking
// a protected backup synchronously first whenever it will convert anything,
// so the backup holds the data as it was. backup is called with the reason to
// name it by. If that backup fails nothing is converted and a Failed result
// is returned. backedUp reports whether backup was called (and succeeded);
// when false the caller may take its backup asynchronously.
//
//   - Not v3 (HOPS 2 data): backup "pre-v3-migration", then MigrateOnStartup,
//     whose converter ends at this build's layout.
//   - v3 at layoutVersion 2 (3.0.x, 3.1.x): backup "pre-3.2-upgrade", then
//     UpgradeStoredLayout.
//   - v3 at any other layoutVersion (a pre-release v3 build's data, or a newer
//     HOPS's): never served as if it were current; the result is Failed,
//     naming the versions, and nothing is written.
func MigrateWithBackup(db *sql.DB, backup func(reason string) error) (res MigrationResult, backedUp bool, err error) {
	doc, lerr := Load(db)
	if errors.Is(lerr, ErrNotV3) {
		if berr := backup(BackupReasonPreV3Migration); berr != nil {
			return failed(MigrationFailBackup, fmt.Sprintf("pre-migration backup failed: %v", berr)), false, nil
		}
		backedUp = true
	}
	if lerr == nil {
		if n, ok := LayoutVersionOf(doc); ok && n == UpgradesFromLayoutVersion {
			if berr := backup(BackupReasonPreLayoutUpgrade); berr != nil {
				detail := fmt.Sprintf("pre-upgrade backup failed: %v", berr)
				slog.Error("config layout upgrade not attempted: the backup before it failed; stored config left untouched", "component", "configdoc", "detail", detail)
				return MigrationResult{Failed: true, Kind: MigrationFailLayoutUpgradeBackup, Detail: detail}, false, nil
			}
			res, err = UpgradeStoredLayout(db)
			if err != nil {
				return postBackupFailure(MigrationFailLayoutUpgrade, err), true, nil
			}
			return res, true, nil
		}
	}
	res, err = MigrateOnStartup(db)
	if err != nil {
		if backedUp {
			return postBackupFailure(MigrationFailConvert, err), backedUp, nil
		}
		return res, backedUp, err
	}
	if res.Failed {
		return res, backedUp, nil
	}
	doc, lerr = Load(db)
	if lerr != nil {
		if backedUp {
			return postBackupFailure(MigrationFailConvert, lerr), backedUp, nil
		}
		return res, backedUp, lerr
	}
	if verr := CheckLayoutVersion(doc); verr != nil {
		detail := "stored config is not in this build's layout form: " + verr.Error() +
			". Pre-release v3 data has no update path; move the database aside and import a v2 export instead."
		slog.Error("stored config layout version mismatch; stored config left untouched", "component", "configdoc", "detail", detail)
		return MigrationResult{Failed: true, Kind: MigrationFailLayout, Detail: detail}, backedUp, nil
	}
	return res, backedUp, nil
}
