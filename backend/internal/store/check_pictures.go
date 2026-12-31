package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
)

// The pictures part of Check database (design §4.7; rulings "missing picture files", owner 2026-11-27:
// "Check database finds it (Recommended)", and "built-ins read from HOPS"): what the database can't
// know by itself. Check database (CheckDatabase) and the start-up check show these; they are the
// store's findings, each with its plain words and where it is used.
//
//   - a picture whose file has gone from disk (with each entry that shows it and where, and whether a
//     backup needs it);
//   - (a full check only) a picture whose file no longer has its fingerprint;
//   - a picture file of HOPS's own in the pictures folder with no row (left by a crash, or a sweep that couldn't
//     delete it), or HOPS's temporary file of a picture being added that HOPS stopped before finishing; what else
//     is there (the admin's own files, which no released HOPS wrote there) is said apart, never as HOPS's leftover;
//   - a built-in key this release doesn't have (a later release removed it, or the data came from a
//     newer HOPS), in the icons, the backgrounds or a category list, with where it is used.
//
// "Couldn't check" is never "all clear" (R2): if the folder or the database can't be read, Check
// answers an error, not an empty list.

// PictureCheck is what the check found.
type PictureCheck struct {
	Missing      []PictureProblem // rows whose file isn't there
	WrongContent []PictureProblem // a full check only: the file's fingerprint isn't its name's
	// NoRow: HOPS's own picture files (named by their fingerprint) with no row: leftover pictures, which Settings ›
	// Backups lists with Delete leftover pictures.
	NoRow []string
	// Temps: HOPS's own temporary file of a picture being added (".adding-…") that was left when HOPS stopped (the
	// next start's sweep removes it).
	Temps []string
	// NotOurs: what else is in the pictures folder: a file HOPS didn't make (the admin's own, which the upgrade leaves
	// where it is: no released HOPS wrote this folder), or a folder. Never HOPS's leftover, never offered for Delete:
	// HOPS leaves it where it is.
	NotOurs     []string
	UnknownKeys []UnknownBuiltIn
	// Checked counts what was looked at, so "nothing found" can be told from "nothing looked at".
	CheckedRows, CheckedFiles, CheckedKeys int
}

// PictureProblem is one picture file with a problem, and who needs it.
type PictureProblem struct {
	File    string
	Entries []PictureEntryUses // the icons and backgrounds that show it
	Backups int                // how many backups need it
}

// PictureEntryUses is an icon or background of yours and where it is used.
type PictureEntryUses struct {
	Table string // icons or backgrounds
	ID    int64
	Name  string
	Uses  []Use
}

// Plain says what the problem is, where, and what to do (R4, R5), in words for the case: an icon's
// missing picture shows HOPS's plain icon, a background's shows what's behind it, and a picture only
// backups need is kept for them, with nothing on a dashboard to change. missing is false for a file
// that changed on disk (a full check).
func (p PictureProblem) Plain(missing bool) string {
	what := "its picture file has gone from HOPS's data folder"
	if !missing {
		what = "its picture file has changed on disk since HOPS stored it"
	}
	if len(p.Entries) == 0 {
		return fmt.Sprintf("A picture %s; nothing on a dashboard uses it. HOPS keeps it for the %s, so there is "+
			"nothing to remove. To be rid of it, delete %s on Settings › Backups", strings.TrimPrefix(what, "its picture file "),
			counted.Words(p.Backups, "backup that needs it", "backups that need it"), plural(p.Backups, "that backup", "those backups"))
	}
	var parts []string
	for _, e := range p.Entries {
		s := entryWords(e.Table, e.Name) + ": " + what
		if len(e.Uses) > 0 {
			s += "; it is used by " + usesPhrase(e.Uses, 0)
		}
		// Where to put it right, with that page's own button words (review 3.6c list r7, R7-2; HOPS lists say Delete).
		if e.Table == "backgrounds" {
			s += ". Delete it on Settings › Backgrounds (HOPS then shows what's behind it), or add the same picture again there with Upload backgrounds"
		} else {
			s += ". Delete it on Settings › Icons (tiles then show HOPS's plain icon, and anything else has no icon), or add the same picture again there with Upload icons"
		}
		parts = append(parts, s)
	}
	s := strings.Join(parts, ". ")
	if p.Backups > 0 {
		s += ". " + counted.Words(p.Backups, "backup also needs it", "backups also need it")
	}
	return s
}

// UnknownBuiltIn is a built-in key this HOPS doesn't have, and where it is used.
type UnknownBuiltIn struct {
	Table string // icons, backgrounds, or a category list
	Key   string
	Uses  []Use
}

// Plain says what the problem is, where, and what to do.
func (u UnknownBuiltIn) Plain() string {
	var what string
	switch u.Table {
	case "icons":
		what = "a built-in icon this release of HOPS doesn't have; HOPS shows its plain icon instead"
	case "backgrounds":
		what = "a built-in background this release of HOPS doesn't have; HOPS shows what's behind it instead"
	default:
		what = "a built-in " + categoryListWords[u.Table] + " category this release of HOPS doesn't have"
	}
	s := what
	if len(u.Uses) > 0 {
		s += ". It is used by " + usesPhrase(u.Uses, 0)
	}
	return s + ". Choose another for each, or remove it"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// Check is the pictures part of Check database. full also reads every file and checks its
// fingerprint (slow on a big folder: the full check only). No read of the database is open while the files are looked
// at, so a long look holds no save up; what looks wrong is then looked up once more, in one read, and only what is
// still so is reported: a picture added or deleted while the check ran is no problem.
func (p *Pictures) Check(ctx context.Context, db *sql.DB, full bool) (*PictureCheck, error) {
	out := &PictureCheck{}
	// Every row: its file there, and (full) with its fingerprint.
	rows, err := db.QueryContext(ctx, `SELECT sha256, media_type FROM picture_files ORDER BY sha256`)
	if err != nil {
		return nil, failure(picturesCheckFailed, "reading the pictures", err)
	}
	type pic struct{ sha, media string }
	var pics []pic
	known := map[string]bool{}
	for rows.Next() {
		var x pic
		if err := rows.Scan(&x.sha, &x.media); err != nil {
			rows.Close()
			return nil, failure(picturesCheckFailed, "reading the pictures", err)
		}
		pics = append(pics, x)
		known[fileName(x.sha, x.media)] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, failure(picturesCheckFailed, "reading the pictures", err)
	}
	var missing, changed []pic
	for _, x := range pics {
		out.CheckedRows++
		path := p.path(x.sha, x.media)
		_, err := p.ops.stat(path)
		step, same := "looking for a picture's file", true
		if err == nil && full {
			step = "reading a picture's file"
			same, err = hasFingerprint(path, x.sha)
		}
		switch {
		case errors.Is(err, os.ErrNotExist):
			missing = append(missing, x)
		case err != nil:
			return nil, failure(picturesCheckFailed, step, err)
		case !same:
			changed = append(changed, x)
		}
	}

	// Every file: its row there. Read under filesMu (no database call while it is held), leaving out
	// the files an add is still working on: their rows may not be committed yet. An add writes its
	// temporary file while holding filesMu, so a temporary file seen here is a leftover, not one in use.
	filesMu.Lock()
	entries, err := os.ReadDir(p.dir)
	busy := map[string]bool{}
	for path, n := range inFlight {
		if n > 0 && filepath.Dir(path) == p.dir {
			busy[filepath.Base(path)] = true
		}
	}
	filesMu.Unlock()
	switch {
	case errors.Is(err, os.ErrNotExist):
		// No folder yet: no files (every row's file is then missing, found above).
	case err != nil:
		return nil, failure(picturesCheckFailed, "reading the pictures folder", err)
	}
	for _, e := range entries {
		out.CheckedFiles++
		name := e.Name()
		switch {
		case known[name] || busy[name]:
		case e.Type().IsRegular() && isPictureFileName(name):
			out.NoRow = append(out.NoRow, name)
		case e.Type().IsRegular() && strings.HasPrefix(name, addingTempPrefix):
			out.Temps = append(out.Temps, name)
		default:
			out.NotOurs = append(out.NotOurs, name)
		}
	}
	sort.Strings(out.Temps)
	sort.Strings(out.NotOurs)

	// What looked wrong, once more, as the database is now.
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, failure(picturesCheckFailed, "starting the check's last read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep
	now := map[string]bool{}
	if err := eachRow(ctx, tx, `SELECT sha256, media_type FROM picture_files`, func(s scanner) error {
		var x pic
		if err := s.Scan(&x.sha, &x.media); err != nil {
			return err
		}
		now[fileName(x.sha, x.media)] = true
		return nil
	}); err != nil {
		return nil, failure(picturesCheckFailed, "reading the pictures once more", err)
	}
	out.NoRow = slices.DeleteFunc(out.NoRow, func(name string) bool { return now[name] })
	sort.Strings(out.NoRow)
	for _, l := range []struct {
		pics []pic
		into *[]PictureProblem
	}{{missing, &out.Missing}, {changed, &out.WrongContent}} {
		for _, x := range l.pics {
			file := fileName(x.sha, x.media)
			if !now[file] {
				continue
			}
			pr, err := problemOf(ctx, tx, x.sha, file)
			if err != nil {
				return nil, failure(picturesCheckFailed, "finding who needs a missing or changed picture", err)
			}
			*l.into = append(*l.into, pr)
		}
	}

	// Every built-in key: one this HOPS has.
	if err := unknownKeys(ctx, tx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// problemOf is who needs picture sha: its entries (with where they are used) and its backups.
func problemOf(ctx context.Context, q querier, sha, file string) (PictureProblem, error) {
	pr := PictureProblem{File: file}
	for _, table := range []string{"icons", "backgrounds"} {
		rows, err := q.QueryContext(ctx, `SELECT id, name FROM `+table+` WHERE picture_sha256 = ?`, sha)
		if err != nil {
			return pr, err
		}
		var found []PictureEntryUses
		for rows.Next() {
			e := PictureEntryUses{Table: table}
			if err := rows.Scan(&e.ID, &e.Name); err != nil {
				rows.Close()
				return pr, err
			}
			found = append(found, e)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return pr, err
		}
		for _, e := range found {
			uses, err := usesOf(ctx, q, table, e.ID)
			if err != nil {
				return pr, err
			}
			e.Uses = useList(uses)
			pr.Entries = append(pr.Entries, e)
		}
	}
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM backups b JOIN backup_set_pictures p ON p.set_id = b.picture_set_id
  WHERE p.picture_sha256 = ?`, sha).Scan(&pr.Backups)
	return pr, err
}

// hasFingerprint reports whether the file at path has fingerprint sha.
func hasFingerprint(path, sha string) (bool, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	return hex.EncodeToString(h.Sum(nil)) == sha, nil
}

// unknownKeys finds every built-in key, in the icons, the backgrounds and the category lists, that this
// HOPS doesn't have.
func unknownKeys(ctx context.Context, q querier, out *PictureCheck) error {
	tables := append([]string{"icons", "backgrounds"}, CategoryLists...)
	for _, table := range tables {
		rows, err := q.QueryContext(ctx, `SELECT id, builtin_key FROM `+table+` WHERE builtin_key IS NOT NULL ORDER BY builtin_key`)
		if err != nil {
			return failure(picturesCheckFailed, "reading the built-ins in "+table, err)
		}
		type row struct {
			id  int64
			key string
		}
		var all []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.key); err != nil {
				rows.Close()
				return failure(picturesCheckFailed, "reading the built-ins in "+table, err)
			}
			all = append(all, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return failure(picturesCheckFailed, "reading the built-ins in "+table, err)
		}
		for _, r := range all {
			out.CheckedKeys++
			var ok bool
			switch table {
			case "icons", "backgrounds":
				_, ok, err = builtInPicture(table, r.key)
				if err != nil {
					return failure(picturesCheckFailed, "reading HOPS's built-in "+table, err)
				}
			default:
				_, ok = BuiltInCategory(table, r.key)
			}
			if ok {
				continue
			}
			u := UnknownBuiltIn{Table: table, Key: r.key}
			switch table {
			case "icons", "backgrounds":
				uses, err := usesOf(ctx, q, table, r.id)
				if err != nil {
					return failure(picturesCheckFailed, "finding where an unknown built-in is used", err)
				}
				u.Uses = useList(uses)
			default:
				refs, err := referencesTo(table + "(id)")
				if err != nil {
					return failure(picturesCheckFailed, "reading what points at "+table, err)
				}
				n, what, err := countUses(ctx, q, refs, r.id)
				if err != nil {
					return failure(picturesCheckFailed, "counting what is in an unknown category", err)
				}
				if n > 0 {
					u.Uses = []Use{{Place: what}}
				}
			}
			out.UnknownKeys = append(out.UnknownKeys, u)
		}
	}
	return nil
}
