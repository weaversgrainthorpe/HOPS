package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Replace picture (Task 5.A8b, owner 2026-12-22: "replace picture"): one of your icons or backgrounds gets a new
// picture through the door, keeping its name, category and every use, so every tile, folder, tab and dashboard that
// shows it shows the new picture. The old picture follows the picture rules: its file and row stay while a backup
// needs it (the backup taken before this change does), and the sweep frees them after that. The new picture, and
// a name or category changed in the same Edit…, are written in one transaction: all of it, or nothing.

// Replaced is what Replace picture did.
type Replaced struct {
	Name    string // the entry's name after the change
	Address string // where HOPS serves its new picture
}

// The refusals of Replace picture (in words for both kinds: a background is never a "picture" in its words, owner
// 2026-11-21, Task 112).
func replaceSamePicture(l pictureList, name string) string {
	return fmt.Sprintf("that file is already what %q shows, so nothing was changed. Choose another file", trunc(name))
}

func replaceTakenPicture(l pictureList, other, name string) string {
	return fmt.Sprintf("that file is already your %s %q, so %q can't show it too: nothing was changed. Use %q where you want "+
		"it, or choose another file", singular(l), trunc(other), trunc(name), trunc(other))
}

func singular(l pictureList) string { return strings.TrimSuffix(l.table, "s") }

// ReplaceIconPicture is Replace picture for the icon of yours id; edit, when not nil, is the name and category the
// same Edit… saves with it.
func (p *Pictures) ReplaceIconPicture(ctx context.Context, db *sql.DB, id int64, b []byte, edit *EntryEdit) (*Replaced, error) {
	return p.replacePicture(ctx, db, iconList, id, b, edit)
}

// ReplaceBackgroundPicture is Replace picture for the background of yours id (as ReplaceIconPicture).
func (p *Pictures) ReplaceBackgroundPicture(ctx context.Context, db *sql.DB, id int64, b []byte, edit *EntryEdit) (*Replaced, error) {
	return p.replacePicture(ctx, db, backgroundList, id, b, edit)
}

func (p *Pictures) replacePicture(ctx context.Context, db *sql.DB, list pictureList, id int64, b []byte, edit *EntryEdit) (*Replaced, error) {
	var out *Replaced
	err := p.withPicturesAs(ctx, db, changeFailed, "the new picture", func(tx *sql.Tx, add *Adder) error {
		if add.closed {
			return failure(changeFailed, "replacing a picture after its transaction ended", errFaultInHOPS)
		}
		var oldSHA, name string
		err := tx.QueryRowContext(ctx, `SELECT picture_sha256, name FROM `+list.table+` WHERE id = ? AND picture_sha256 IS NOT NULL`, id).
			Scan(&oldSHA, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return refusedChange(entryGone(list), fmt.Sprintf("no %s row %d", list.table, id))
		}
		if err != nil {
			return failure(changeFailed, "reading the entry", err)
		}
		media, err := takes(list, b, false) // the upload's own refusals, word for word
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		sha := hex.EncodeToString(sum[:])
		// Its own file again is refused only when it is there: a missing or damaged one is put back below (A05-3).
		if sha == oldSHA && sameBytes(p.path(sha, media), sha) {
			return refusedChange(replaceSamePicture(list, name), "the same picture")
		}
		var other string
		err = tx.QueryRowContext(ctx, `SELECT name FROM `+list.table+` WHERE picture_sha256 = ? AND id <> ?`, sha, id).Scan(&other)
		switch {
		case err == nil:
			return refusedChange(replaceTakenPicture(list, other, name), "the picture is another entry's")
		case !errors.Is(err, sql.ErrNoRows):
			return failure(changeFailed, "looking for the same picture in "+list.table, err)
		}
		pend, err := p.ensureFile(sha, media, b)
		if pend != nil {
			add.pending = append(add.pending, pend)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES (?, ?, ?, ?)
ON CONFLICT (sha256) DO NOTHING`, sha, media, len(b), hopstime.NowMillis()); err != nil {
			return failure(changeFailed, "adding the picture's row", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE `+list.table+` SET picture_sha256 = ? WHERE id = ?`, sha, id); err != nil {
			return failure(changeFailed, "giving the entry its new picture", err)
		}
		if edit != nil {
			if err := editYours(ctx, tx, list, id, edit.Name, *edit); err != nil {
				return err
			}
			if err := tx.QueryRowContext(ctx, `SELECT name FROM `+list.table+` WHERE id = ?`, id).Scan(&name); err != nil {
				return failure(changeFailed, "reading the entry's name", err)
			}
		}
		out = &Replaced{Name: name, Address: picturesAddress(sha, media)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
