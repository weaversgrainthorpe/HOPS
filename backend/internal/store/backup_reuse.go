package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// MakeUnlessCurrent is Make for the safety backup before an upgrade. When the newest backup of that reason and
// release is still pinned and already holds the data as it is now (every table a backup keeps whole: the
// dashboards, the pictures' entries, the settings), no new backup is made and that one is returned (reused).
// What a backup doesn't keep whole (the notices, the upgrade's list of changes, Discovery's file entries) isn't
// compared: they don't change what a restore of the safety backup gives back. Without this, a start that
// stops after the backup and before the upgrade is recorded would make another pinned backup, never cleaned up,
// at every restart until the disk was full. An earlier backup in an older form (the conversion's own) is "not the
// same". Any trouble reading the earlier backup means "not the same" too: a new one is made, never skipped.
func (s *BackupService) MakeUnlessCurrent(ctx context.Context, reason, upgradeTo string) (made *Made, reused bool, err error) {
	if b := s.newestHoldingCurrentData(ctx, reason, upgradeTo); b != nil {
		s.noteMade(reason, nil)
		return &Made{Backup: *b}, true, nil
	}
	made, err = s.Make(ctx, reason, upgradeTo)
	return made, false, err
}

func (s *BackupService) newestHoldingCurrentData(ctx context.Context, reason, upgradeTo string) *Backup {
	s.makeMu.Lock() // as Make does for every backup but the one before a save (which never comes here)
	defer s.makeMu.Unlock()
	list, err := ListBackups(ctx, s.db) // newest first
	if err != nil {
		slog.Warn("couldn't look for an earlier safety backup; a new one is made", "component", "backup", "error", err)
		return nil
	}
	for i := range list {
		b := &list[i]
		if b.Reason != reason || b.UpgradeTo != upgradeTo {
			continue
		}
		if b.DamagedAt != 0 || !b.Pinned {
			return nil // unpinned since: the clean-up may delete it, so it can't stand as the safety backup
		}
		same, err := s.holdsCurrentData(ctx, b.FileName)
		if err != nil {
			slog.Warn("couldn't compare the earlier safety backup with the data; a new one is made", "component", "backup",
				"name", b.FileName, "error", err)
			return nil
		}
		if !same {
			return nil
		}
		return b
	}
	return nil
}

// holdsCurrentData: the backup's kept tables hold exactly what the database's do now.
func (s *BackupService) holdsCurrentData(ctx context.Context, name string) (bool, error) {
	tmp := filepath.Join(s.Dir(), backupTempPrefix+"compare-"+name+".tmp")
	defer func() {
		for _, p := range []string{tmp, tmp + "-journal"} {
			_ = os.Remove(p) // a leftover is swept and said at the next start (SweepBackupTemps)
		}
	}()
	_ = os.Remove(tmp) // a stopped earlier try's file
	if err := gunzipTo(filepath.Join(s.Dir(), name), tmp, 0); err != nil {
		return false, err
	}
	copyDB, err := openCopyReadOnly(tmp)
	if err != nil {
		return false, err
	}
	defer copyDB.Close()
	// The newest "Before the upgrade" backup can be in an older form (the one a conversion from 3.0/3.1 made,
	// listed at the upgrade): it never holds the data as it is now, which is in the new form (R3.6b follow-up).
	switch form, err := FindForm(ctx, copyDB); {
	case err != nil:
		return false, fmt.Errorf("reading which form the backup is in: %w", err)
	case form != FormNew:
		slog.Info("the earlier safety backup holds the data in an older form, not as it is now; a new one is made",
			"component", "backup", "name", name)
		return false, nil
	}
	live, err := keptDataPrint(ctx, s.db)
	if err != nil {
		return false, fmt.Errorf("reading the data: %w", err)
	}
	kept, err := keptDataPrint(ctx, copyDB)
	if err != nil {
		return false, fmt.Errorf("reading the backup: %w", err)
	}
	return live == kept, nil
}

// keptDataPrint is a fingerprint of every table a backup keeps whole (scrubKeep), row by row; nothing is held
// in memory but one row.
func keptDataPrint(ctx context.Context, db *sql.DB) (string, error) {
	var tables []string
	for t, rule := range scrubRules {
		if rule == scrubKeep {
			tables = append(tables, t)
		}
	}
	return tablesPrint(ctx, db, tables)
}

// ContentPrint is a backup's content fingerprint (backups.content_sha256): every table of the scrubbed database
// copy, with its columns and rows, row by row, whatever the file's name, its compression or the bytes SQLite laid
// them out in (a copy scrubbed again, or compacted, prints the same). Two backups with the same print hold the
// same data: Add a backup from a file refuses a file whose print a listed backup has (owner 2026-12-05). Works on
// either form (an old-form backup's own tables).
func ContentPrint(ctx context.Context, db *sql.DB) (string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY name`)
	if err != nil {
		return "", err
	}
	var tables []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			rows.Close()
			return "", err
		}
		tables = append(tables, t)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return "", err
	}
	if len(tables) == 0 {
		return "", errors.New("the database has no tables")
	}
	return tablesPrint(ctx, db, tables)
}

// tablesPrint fingerprints the named tables (sorted), each with its columns and its rows in the order of every
// column; nothing is held in memory but one row.
func tablesPrint(ctx context.Context, db *sql.DB, tables []string) (string, error) {
	tables = slices.Clone(tables)
	sort.Strings(tables)
	h := sha256.New()
	for _, t := range tables {
		quoted := `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
		rows, err := db.QueryContext(ctx, `SELECT * FROM `+quoted)
		if err != nil {
			return "", err
		}
		cols, err := rows.Columns()
		if err != nil {
			rows.Close()
			return "", err
		}
		rows.Close()
		order := make([]string, len(cols))
		for i := range cols {
			order[i] = fmt.Sprint(i + 1)
		}
		rows, err = db.QueryContext(ctx, `SELECT * FROM `+quoted+` ORDER BY `+strings.Join(order, ", "))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "table %s %s\n", t, strings.Join(cols, ","))
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		for rows.Next() {
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return "", err
			}
			for _, v := range vals {
				printValue(h, v)
			}
			h.Write([]byte{'\n'})
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// printValue writes v into the print h: its kind and length, then its bytes as they are (never a formatted copy,
// so a large value costs no more than reading it: 3.6b review S10, Pi Zero).
func printValue(h io.Writer, v any) {
	switch x := v.(type) {
	case nil:
		_, _ = io.WriteString(h, "n\x00")
	case []byte:
		_, _ = io.WriteString(h, "b"+strconv.Itoa(len(x))+":")
		_, _ = h.Write(x)
		_, _ = io.WriteString(h, "\x00")
	case string:
		_, _ = io.WriteString(h, "s"+strconv.Itoa(len(x))+":")
		_, _ = io.WriteString(h, x)
		_, _ = io.WriteString(h, "\x00")
	case int64:
		_, _ = io.WriteString(h, "i"+strconv.FormatInt(x, 10)+"\x00")
	case float64:
		_, _ = io.WriteString(h, "f"+strconv.FormatFloat(x, 'g', -1, 64)+"\x00")
	default:
		_, _ = fmt.Fprintf(h, "%T:%v\x00", v, v)
	}
}

// PicturesOnlyFor is how many picture files only these backups need, and their size together: the files the
// sweep deletes once these backups are deleted (Clean up now's preview says so before anything is deleted).
func (s *BackupService) PicturesOnlyFor(ctx context.Context, backups []Backup) (files int, bytes int64, err error) {
	if len(backups) == 0 {
		return 0, 0, nil
	}
	refs, err := referencesTo("picture_files(sha256)")
	if err != nil {
		return 0, 0, failure(cleanupPicturesFailed, "reading what points at picture files", err)
	}
	ids := make([]string, len(backups))
	for i, b := range backups {
		ids[i] = fmt.Sprint(b.ID)
	}
	in := strings.Join(ids, ",")
	var others []reference
	for _, r := range refs {
		if r.table != "backup_set_pictures" {
			others = append(others, r)
		}
	}
	err = s.db.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(bytes), 0) FROM picture_files pf WHERE `+unusedWhereSha(others)+`
		AND EXISTS (SELECT 1 FROM backup_set_pictures x JOIN backups b ON b.picture_set_id = x.set_id
		  WHERE x.picture_sha256 = pf.sha256 AND b.id IN (`+in+`))
		AND NOT EXISTS (SELECT 1 FROM backup_set_pictures x JOIN backups b ON b.picture_set_id = x.set_id
		  WHERE x.picture_sha256 = pf.sha256 AND b.id NOT IN (`+in+`))`).Scan(&files, &bytes)
	if err != nil {
		return 0, 0, failure(cleanupPicturesFailed, "counting the pictures only these backups need", err)
	}
	return files, bytes, nil
}

const cleanupPicturesFailed = "couldn't work out which pictures only these backups use"
