package settings

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// One backup number (Task 172, owner 2026-11-25). 3.0 and 3.1 had three
// retention settings ("Always keep the newest", "Also keep every backup newer
// than", "Never keep more than"); 3.2 has one, "Number of backups kept"
// (KeyBackupCount): since Task 187, how many backups that aren't pinned HOPS
// keeps (pinned ones don't count). The move runs once per
// database (settings_once), in one transaction with its record, so it is
// never made without its notice nor recorded without being made. A restored
// 3.0/3.1 backup moves again at its first start.

// The keys 3.0 and 3.1 stored. Read only by the one-time move.
const (
	oldKeyBackupKeepCount = "backup.keep_count"
	oldKeyBackupKeepDays  = "backup.keep_days"
	oldKeyBackupMaxCount  = "backup.max_count"
)

// oldMaxCountDefault is the old "Never keep more than" default.
const oldMaxCountDefault = 100

// backupCountMoveID marks, in settings_once, that the move has run.
const backupCountMoveID = "backup-count-v1"

// BackupCountMove is what the one-time move did, for its notice.
type BackupCountMove struct {
	// Upgraded: an older HOPS's retention settings were found and moved. False
	// on a new install (or a 2.x one, which had none): no notice.
	Upgraded bool `json:"upgraded"`
	// To is the number set.
	To int `json:"to"`
	// FromMaxCount is the stored "Never keep more than" ("" if there was none).
	FromMaxCount string `json:"fromMaxCount,omitempty"`
	// Unmapped: the old value couldn't be read (missing, not a number, or out
	// of range), so To is the default; the notice says so.
	Unmapped bool `json:"unmapped,omitempty"`
	// At is when the move ran (UTC).
	At time.Time `json:"at"`
}

// moveRetention runs the one-time move (seedAndLoad, before seeding).
// The rule (owner): if the old "Never keep more than" was changed from its
// default, use that value; otherwise 100, so an install on the old defaults
// loses nothing. The old rows are deleted with the move, so no stale copy of
// the old settings stays behind.
func (s *Service) moveRetention() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // #nosec G104 -- a no-op after Commit; the error that matters is returned
	var detail string
	err = tx.QueryRow(`SELECT detail FROM settings_once WHERE id = ?`, backupCountMoveID).Scan(&detail)
	switch {
	case err == nil:
		var m BackupCountMove
		if err := json.Unmarshal([]byte(detail), &m); err != nil {
			return fmt.Errorf("read the record of the backup number move: %w", err)
		}
		s.backupMove = m
		return tx.Commit()
	case err != sql.ErrNoRows:
		return err
	}
	old := map[string]string{}
	rows, err := tx.Query(`SELECT key, value FROM app_settings WHERE key IN (?, ?, ?)`, oldKeyBackupKeepCount, oldKeyBackupKeepDays, oldKeyBackupMaxCount)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close() // #nosec G104 -- the scan error is returned
			return err
		}
		old[k] = v
	}
	if err := rows.Err(); err != nil {
		rows.Close() // #nosec G104 -- the iteration error is returned
		return err
	}
	rows.Close() // #nosec G104 -- read-only query, fully read
	m := BackupCountMove{Upgraded: len(old) > 0, To: oldMaxCountDefault, At: time.Now().UTC()}
	def := defByKey[KeyBackupCount]
	if m.Upgraded {
		raw, had := old[oldKeyBackupMaxCount]
		m.FromMaxCount = raw
		v, perr := strconv.Atoi(raw)
		switch {
		case !had || perr != nil || v < def.Min || v > def.Max:
			m.Unmapped = true
		case v != oldMaxCountDefault:
			m.To = v
		}
		if _, err := tx.Exec(`INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, KeyBackupCount, strconv.Itoa(m.To), hopstime.Stamp(m.At)); err != nil {
			return fmt.Errorf("set %q: %w", KeyBackupCount, err)
		}
		if _, err := tx.Exec(`DELETE FROM app_settings WHERE key IN (?, ?, ?)`, oldKeyBackupKeepCount, oldKeyBackupKeepDays, oldKeyBackupMaxCount); err != nil {
			return fmt.Errorf("remove the old backup settings: %w", err)
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO settings_once (id, detail, applied_at) VALUES (?, ?, ?)`, backupCountMoveID, string(b), hopstime.Stamp(m.At)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if m.Upgraded {
		slog.Info("the three backup settings were moved to one, Number of backups kept", "component", "settings",
			"to", m.To, "from_max_count", m.FromMaxCount, "unmapped", m.Unmapped)
	}
	s.backupMove = m
	return nil
}

// BackupCountMove returns what the one-time move did on this database.
func (s *Service) BackupCountMove() BackupCountMove {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.backupMove
}

// BackupCountUnreadable reports whether the saved Number of backups kept
// couldn't be used (not a number, or outside 3–1000), so HOPS uses the
// default until it is saved (Adjustments has it too).
func (s *Service) BackupCountUnreadable() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, bad := s.adjusted[KeyBackupCount]
	return bad
}
