package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The picture store (design §2.4; ruling "one picture, one id"). Every picture of yours (an icon or a
// background) is one file in the data folder's pictures/ folder, named by its fingerprint
// (pictures/<sha256>.<ext>), with one picture_files row. The same bytes are never stored twice:
// identical means the same fingerprint, never "looks the same" (owner: "it must be identical").
//
// The one door: every way a picture arrives (an upload, a page's own icon from Discovery, an import, a
// restore, the upgrade) comes in through AddIcon / AddBackground (or their In forms, inside the
// caller's transaction). The door never fetches anything (fetching is its callers' job, R1, tenet 10);
// it takes bytes the caller already has. It:
//  1. tells the picture's kind by its first bytes (never the name or what the caller says);
//  2. fingerprints the bytes; if that fingerprint is already an entry in the list, it uses that entry
//     and says which ("This picture is already in Your icons as "Plex"; HOPS used that one"), writing
//     the file again only if it has gone from disk;
//  3. otherwise writes the file (a temporary file, then renamed into place, so there is never a half
//     file under a picture's name) and adds the picture_files row and the entry, in one transaction.
//     If the rows can't be written, the file it wrote is removed again, so no file is left without its
//     row and no row without its file.
//
// The sweep (SweepPictures) deletes a picture's row and file when no icon, no background and no backup
// uses its fingerprint.

// Pictures is one data folder's pictures/ folder and its door.
type Pictures struct {
	dir string
	ops fileOps
}

// fileOps are the file operations the store makes, so a test can make one fail.
type fileOps struct {
	mkdirAll   func(path string, perm os.FileMode) error
	createTemp func(dir, pattern string) (*os.File, error)
	write      func(f *os.File, b []byte) (int, error)
	rename     func(from, to string) error
	remove     func(path string) error
	stat       func(path string) (os.FileInfo, error)
}

var osOps = fileOps{
	mkdirAll:   os.MkdirAll,
	createTemp: os.CreateTemp,
	write:      func(f *os.File, b []byte) (int, error) { return f.Write(b) },
	rename:     os.Rename,
	remove:     os.Remove,
	stat:       os.Stat,
}

// NewPictures is the pictures folder dir (the data folder's pictures/). It is made when the first
// picture arrives.
func NewPictures(dir string) *Pictures { return &Pictures{dir: filepath.Clean(dir), ops: osOps} }

// Dir is the pictures folder.
func (p *Pictures) Dir() string { return p.dir }

// fileName is a picture's file name: its fingerprint and the ending for its kind.
func fileName(sha, mediaType string) string { return sha + "." + mediaExt[mediaType] }

// path is a picture's file.
func (p *Pictures) path(sha, mediaType string) string {
	return filepath.Join(p.dir, fileName(sha, mediaType))
}

// A NewPicture is a picture arriving at the door.
type NewPicture struct {
	Bytes []byte
	// Name is the entry's name, used only when the picture isn't in the list yet (yours always has one).
	Name string
	// Category is where a new entry goes: a built-in category's key in the list ("uploads", "media"),
	// or "yours:<id>"; empty is the list's built-in Uploads category.
	Category string
}

// Added is what the door did.
type Added struct {
	ID   int64  // the entry's id
	Ref  string // the entry as a dashboard points at it: "yours:<id>"
	Name string // the entry's name (an existing entry keeps its own)
	// Reused: the same picture was already an entry in the list, so HOPS used it and added nothing.
	Reused bool
	// Notice says which entry HOPS used, for the admin (R2: an identical add is never silent); empty
	// when the picture was new.
	Notice string
}

// A pictureList is the icons list or the backgrounds list, as the door sees it.
type pictureList struct {
	table      string   // icons, backgrounds
	categories string   // its category table
	uploads    string   // its built-in Uploads category's key
	yourWords  string   // "Your icons"
	media      []string // the kinds of picture it takes
}

var (
	iconList = pictureList{table: "icons", categories: IconCategories, uploads: "uploads", yourWords: "Your icons",
		media: []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/svg+xml"}}
	backgroundList = pictureList{table: "backgrounds", categories: BackgroundCategories, uploads: "uploaded",
		yourWords: "Your backgrounds", media: PictureMediaTypes}
)

// AddIcon brings a picture in as an icon of yours, in a transaction of its own.
func (p *Pictures) AddIcon(ctx context.Context, db *sql.DB, in NewPicture) (*Added, error) {
	return p.addAlone(ctx, db, iconList, in)
}

// AddBackground brings a picture in as a background of yours, in a transaction of its own.
func (p *Pictures) AddBackground(ctx context.Context, db *sql.DB, in NewPicture) (*Added, error) {
	return p.addAlone(ctx, db, backgroundList, in)
}

// AddIconIn is AddIcon inside the caller's transaction (an import, a restore, Discovery's Add, which
// also write what uses the picture). The caller MUST call the Pending's Done once its transaction has
// committed or rolled back: a file the door wrote is removed again if it didn't commit.
func (p *Pictures) AddIconIn(ctx context.Context, tx *sql.Tx, in NewPicture) (*Added, *Pending, error) {
	return p.add(ctx, tx, iconList, in)
}

// AddBackgroundIn is AddBackground inside the caller's transaction (see AddIconIn).
func (p *Pictures) AddBackgroundIn(ctx context.Context, tx *sql.Tx, in NewPicture) (*Added, *Pending, error) {
	return p.add(ctx, tx, backgroundList, in)
}

func (p *Pictures) addAlone(ctx context.Context, db *sql.DB, list pictureList, in NewPicture) (*Added, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, failure(addFailed, "starting to add the picture", err)
	}
	a, pend, err := p.add(ctx, tx, list, in)
	if err != nil {
		_ = tx.Rollback() // the error being returned says what failed; the rollback undoes every write
		pend.Done(false)
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		pend.Done(false)
		return nil, failure(addFailed, "committing the picture", err)
	}
	pend.Done(true)
	return a, nil
}

// add is the door, inside transaction q. The Pending is never nil.
func (p *Pictures) add(ctx context.Context, q querier, list pictureList, in NewPicture) (*Added, *Pending, error) {
	pend := &Pending{}
	if len(in.Bytes) == 0 {
		return nil, pend, refusedAdd(pictureEmpty, "no bytes")
	}
	media := pictureKind(in.Bytes)
	if media == "" || !contains(list.media, media) {
		return nil, pend, refusedAdd(pictureUnknownKind(list), "kind "+orNone(media))
	}
	sum := sha256.Sum256(in.Bytes)
	sha := hex.EncodeToString(sum[:])

	// The same picture already an entry in this list: use it, and say so.
	var id int64
	var name string
	err := q.QueryRowContext(ctx, `SELECT id, name FROM `+list.table+` WHERE picture_sha256 = ?`, sha).Scan(&id, &name)
	switch {
	case err == nil:
		pend, err = p.ensureFile(sha, media, in.Bytes)
		if err != nil {
			return nil, pend, err
		}
		return &Added{ID: id, Ref: YoursRef(id), Name: name, Reused: true, Notice: alreadyThere(list, name)}, pend, nil
	case !errors.Is(err, sql.ErrNoRows):
		return nil, pend, failure(addFailed, "looking for the same picture in "+list.table, err)
	}

	name = strings.TrimSpace(in.Name)
	if name == "" {
		return nil, pend, refusedAdd(pictureNoName, "blank name")
	}
	ref := in.Category
	if ref == "" {
		ref = list.uploads
	}
	cat, ok, err := resolveCategory(ctx, q, list.categories, ref)
	if err != nil {
		return nil, pend, failure(addFailed, "finding the category "+trunc(ref), err)
	}
	if !ok {
		return nil, pend, refusedAdd(pictureNoCategory, "no category "+trunc(ref)+" in "+list.categories)
	}

	pend, err = p.ensureFile(sha, media, in.Bytes)
	if err != nil {
		return nil, pend, err
	}
	now := hopstime.NowMillis()
	if _, err := q.ExecContext(ctx, `INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES (?, ?, ?, ?)
ON CONFLICT (sha256) DO NOTHING`, sha, media, len(in.Bytes), now); err != nil {
		return nil, pend, failure(addFailed, "adding the picture's row", err)
	}
	r, err := q.ExecContext(ctx, `INSERT INTO `+list.table+` (picture_sha256, name, category_id, added_at) VALUES (?, ?, ?, ?)`,
		sha, name, cat, now)
	if err != nil {
		return nil, pend, failure(addFailed, "adding the "+list.table+" entry", err)
	}
	if id, err = r.LastInsertId(); err != nil {
		return nil, pend, failure(addFailed, "reading the new entry's number", err)
	}
	return &Added{ID: id, Ref: YoursRef(id), Name: name}, pend, nil
}

// The files the door is still working on: a file here may have a row that isn't committed yet, so the
// sweep never removes it. filesMu also makes the door's check-and-write and the sweep's removals take
// turns.
var (
	filesMu  sync.Mutex
	inFlight = map[string]int{} // a picture file's path → how many adds are working on it
)

// Pending is a picture file the door is working on, until the transaction that adds its row ends.
type Pending struct {
	path  string
	wrote bool // the door wrote the file (it wasn't there), so it goes if the rows don't commit
	ops   fileOps
	done  bool
}

// Done ends the door's work on the file: committed says whether the transaction holding its rows
// committed. If it didn't, a file the door wrote is removed again. It is safe to call more than once,
// and on a Pending with no file.
func (pd *Pending) Done(committed bool) {
	if pd == nil || pd.path == "" || pd.done {
		return
	}
	pd.done = true
	filesMu.Lock()
	defer filesMu.Unlock()
	if inFlight[pd.path]--; inFlight[pd.path] <= 0 {
		delete(inFlight, pd.path)
	}
	if !committed && pd.wrote && inFlight[pd.path] == 0 {
		// The rows were never stored: the file goes with them. If it can't be removed it is a file with
		// no row, which Check database lists (FilesWithNoRow) with Delete; nothing uses it.
		_ = pd.ops.remove(pd.path) // a file left behind is listed by Check database (FilesWithNoRow)
	}
}

// ensureFile makes sure the picture's file is in the folder, writing it if it isn't, and marks it as
// being worked on.
func (p *Pictures) ensureFile(sha, media string, b []byte) (*Pending, error) {
	path := p.path(sha, media)
	filesMu.Lock()
	defer filesMu.Unlock()
	pend := &Pending{path: path, ops: p.ops}
	if _, err := p.ops.stat(path); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return &Pending{}, failure(addFailed, "checking for the picture's file", err)
		}
		if err := p.writeFile(path, b); err != nil {
			return &Pending{}, err
		}
		pend.wrote = true
	}
	inFlight[path]++
	return pend, nil
}

// writeFile writes b to path through a temporary file in the same folder, renamed into place once it
// is whole, so a picture's name never holds half a file. A failure removes the temporary file.
func (p *Pictures) writeFile(path string, b []byte) error {
	if err := p.ops.mkdirAll(p.dir, 0o755); err != nil { // #nosec G301 -- pictures are served to the browser; not secret
		return failure(pictureWriteFailed, "making the pictures folder", err)
	}
	f, err := p.ops.createTemp(p.dir, ".adding-*")
	if err != nil {
		return failure(pictureWriteFailed, "starting the picture's file", err)
	}
	tmp := f.Name()
	fail := func(step string, err error) error {
		_ = f.Close()         // already failing; the error returned says why
		_ = p.ops.remove(tmp) // a leftover temporary file is listed by Check database (FilesWithNoRow)
		return failure(pictureWriteFailed, step, err)
	}
	n, err := p.ops.write(f, b)
	if err == nil && n != len(b) {
		err = fmt.Errorf("wrote %d of %d bytes", n, len(b))
	}
	if err != nil {
		return fail("writing the picture's file", err)
	}
	if err := f.Sync(); err != nil {
		return fail("writing the picture's file to disk", err)
	}
	if err := f.Close(); err != nil {
		_ = p.ops.remove(tmp) // a leftover temporary file is listed by Check database (FilesWithNoRow)
		return failure(pictureWriteFailed, "closing the picture's file", err)
	}
	if err := p.ops.rename(tmp, path); err != nil {
		_ = p.ops.remove(tmp) // a leftover temporary file is listed by Check database (FilesWithNoRow)
		return failure(pictureWriteFailed, "putting the picture's file in place", err)
	}
	return nil
}

// pictureKind is the kind of picture b is, by its first bytes, or "" for anything HOPS can't use.
func pictureKind(b []byte) string {
	switch t := http.DetectContentType(b); t {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "video/mp4", "video/webm":
		return t
	}
	if isSVG(b) {
		return "image/svg+xml"
	}
	return ""
}

// isSVG: an SVG picture's text starts (after an XML declaration, comments and white space) with <svg.
func isSVG(b []byte) bool {
	s := bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	for {
		s = bytes.TrimLeft(s, " \t\r\n")
		switch {
		case bytes.HasPrefix(s, []byte("<?xml")), bytes.HasPrefix(s, []byte("<!--")), bytes.HasPrefix(s, []byte("<!DOCTYPE svg")):
			end := []byte(">")
			if bytes.HasPrefix(s, []byte("<!--")) {
				end = []byte("-->")
			}
			i := bytes.Index(s, end)
			if i < 0 {
				return false
			}
			s = s[i+len(end):]
		default:
			return bytes.HasPrefix(s, []byte("<svg")) && len(s) > 4 && strings.ContainsRune(" \t\r\n>", rune(s[4]))
		}
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func orNone(s string) string {
	if s == "" {
		return "not recognised"
	}
	return s
}
