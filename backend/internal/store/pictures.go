package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
)

// The picture store (design §2.4; ruling "one picture, one id"). Every picture of yours (an icon or a
// background) is one file in the data folder's pictures/ folder, named by its fingerprint
// (pictures/<sha256>.<ext>), with one picture_files row. The same bytes are never stored twice:
// identical means the same fingerprint, never "looks the same" (owner: "it must be identical").
//
// The one door: every way a picture arrives (an upload, a page's own icon from Discovery, an import, a
// restore, the upgrade) comes in through AddIcon / AddBackground, or, when the caller also writes what
// uses the picture, through WithPictures, whose transaction the door owns. The door never fetches anything (fetching is its callers' job, R1, tenet 10);
// it takes bytes the caller already has. It:
//  1. tells the picture's kind by its first bytes (never the name or what the caller says);
//  2. fingerprints the bytes; if that fingerprint is already an entry in the list, it uses that entry
//     and says which ("This picture is already one of your icons, "Plex"; HOPS used that one"), writing
//     the file again only if it has gone from disk;
//  3. otherwise writes the file (a temporary file, then renamed into place, so there is never a half
//     file under a picture's name) and adds the picture_files row and the entry, in one transaction.
//     If the rows don't commit, a file it wrote is removed again unless a committed picture row needs
//     it, so no file is left without its row and no row without its file.
//
// Files and the database: filesMu makes the door's file work, the end of an add and the sweep's
// removals take turns, but it is NEVER held across a database call (HOPS has one database connection,
// so a lock held while waiting for it could wait for ever). Instead each file has a turn count (gens):
// a decision made from the database outside the lock stands only if no add touched the file meanwhile.
//
// The sweep (Sweep) deletes a picture's row and file when no icon, no background and no backup
// uses its fingerprint.

// Pictures is one data folder's pictures/ folder and its door.
type Pictures struct {
	dir string
	ops fileOps
	// Test hooks, nil in HOPS: beforeFinish runs after an add's transaction ends and before its files
	// are settled; afterSweepRows runs after the sweep's rows are gone and before its files go;
	// sweepBeforeQueries runs after the sweep's turn snapshot and before its row checks;
	// finishBeforeLock and sweepBeforeLock run after the row check and before the final filesMu turn.
	beforeFinish, afterSweepRows, sweepBeforeQueries, finishBeforeLock, sweepBeforeLock func()
}

// fileOps are the file operations the store makes, so a test can make one fail.
type fileOps struct {
	mkdirAll   func(path string, perm os.FileMode) error
	createTemp func(dir, pattern string) (*os.File, error)
	write      func(f *os.File, b []byte) (int, error)
	rename     func(from, to string) error
	remove     func(path string) error
	stat       func(path string) (os.FileInfo, error)
	syncDir    func(dir string) error
}

var osOps = fileOps{
	mkdirAll:   os.MkdirAll,
	createTemp: os.CreateTemp,
	write:      func(f *os.File, b []byte) (int, error) { return f.Write(b) },
	rename:     os.Rename,
	remove:     os.Remove,
	stat:       os.Stat,
	syncDir:    restoreswap.SyncDir,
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
	// or "yours:<id>"; empty is the list's built-in Uploads category (Discovered for a picture Discovery found).
	Category string
	// AddedBy is how it came in: one of PictureOrigins for an icon (AddedByUpload, AddedByAddress,
	// AddedByDiscovery), one of BackgroundOrigins for a background (never AddedByDiscovery).
	// Required: the door fails, writing nothing, without one, so no picture of yours is ever stored with no
	// tag or a guessed one. It is stored only on a new entry; a picture already in the list keeps the
	// origin it first came in with.
	AddedBy string
	// Had: HOPS had this picture already (an older HOPS's own at its upgrade, or one in an export HOPS wrote), so an
	// SVG that declares its own entities is kept as it was (A05-1). Any other picture that does is refused.
	Had bool
}

// Added is what the door did.
type Added struct {
	ID   int64  // the entry's id
	Ref  string // the entry as a dashboard points at it: "yours:<id>"
	Name string // the entry's name (an existing entry keeps its own)
	// Address is where HOPS serves its picture (/pictures/<sha256>.<ext>).
	Address string
	// Reused: the same picture was already an entry in the list, so HOPS used it and added nothing.
	Reused bool
	// Notice says which entry HOPS used, for the admin (R2: an identical add is never silent); empty
	// when the picture was new.
	Notice string
	// SameName: a new entry whose name another of yours in the list already has, said with how to give that one this
	// picture instead (Task 5.A8b, owner 2026-12-22); empty otherwise.
	SameName string
}

// A pictureList is the icons list or the backgrounds list, as the door sees it.
type pictureList struct {
	table      string   // icons, backgrounds
	categories string   // its category table
	uploads    string   // its built-in Uploads category's key
	found      string   // its built-in Discovered category's key ("" for a list Discovery never adds to)
	page       string   // the Settings page that lists them: "Icons"
	media      []string // the kinds of picture it takes
	origins    []string // the ways one of yours may come in (its added_by list)
}

var (
	iconList = pictureList{table: "icons", categories: IconCategories, uploads: "uploads", found: "found", page: "Icons",
		media: imagesOnly(PictureMediaTypes), origins: PictureOrigins}
	backgroundList = pictureList{table: "backgrounds", categories: BackgroundCategories, uploads: "uploaded",
		page: "Backgrounds", media: PictureMediaTypes, origins: BackgroundOrigins}
)

// imagesOnly is the picture kinds that are images (an icon is never a video).
func imagesOnly(kinds []string) []string {
	var out []string
	for _, k := range kinds {
		if strings.HasPrefix(k, "image/") {
			out = append(out, k)
		}
	}
	return out
}

// AddIcon brings a picture in as an icon of yours, in a transaction of its own.
func (p *Pictures) AddIcon(ctx context.Context, db *sql.DB, in NewPicture) (*Added, error) {
	var a *Added
	err := p.WithPictures(ctx, db, func(_ *sql.Tx, add *Adder) (err error) {
		a, err = add.Icon(in)
		return err
	})
	return a, err
}

// AddBackground brings a picture in as a background of yours, in a transaction of its own.
func (p *Pictures) AddBackground(ctx context.Context, db *sql.DB, in NewPicture) (*Added, error) {
	var a *Added
	err := p.WithPictures(ctx, db, func(_ *sql.Tx, add *Adder) (err error) {
		a, err = add.Background(in)
		return err
	})
	return a, err
}

// An Adder brings pictures in through the door inside one WithPictures transaction.
type Adder struct {
	p       *Pictures
	ctx     context.Context
	tx      *sql.Tx
	pending []*pending
	closed  bool
}

// Icon brings a picture in as an icon of yours, in the WithPictures transaction.
func (a *Adder) Icon(in NewPicture) (*Added, error) { return a.add(iconList, in) }

// Background brings a picture in as a background of yours, in the WithPictures transaction.
func (a *Adder) Background(in NewPicture) (*Added, error) { return a.add(backgroundList, in) }

// Kept brings in a picture only a backup needs (an older version of a picture an old backup used, from
// the old attic): its file and its picture_files row, and no entry in a list, so it stays exactly as long as
// a backup needs it (design §2.4: "a picture you delete stays exactly as long as a backup needs it, stored
// once"; the sweep, usage.go). The same file arriving twice is one row. It answers the fingerprint.
func (a *Adder) Kept(b []byte) (string, error) {
	if a.closed {
		return "", failure(addFailed, "adding a picture after its transaction ended", fmt.Errorf("%w: adder used after WithPictures returned", errFaultInHOPS))
	}
	if len(b) == 0 {
		return "", refusedAdd(pictureEmpty, "no bytes")
	}
	media := pictureKind(b)
	if !contains(PictureMediaTypes, media) {
		return "", refusedAdd(pictureUnknownKind(backgroundList), "kind "+orNone(media))
	}
	sum := sha256.Sum256(b)
	sha := hex.EncodeToString(sum[:])
	pend, err := a.p.ensureFile(sha, media, b)
	if pend != nil {
		a.pending = append(a.pending, pend)
	}
	if err != nil {
		return "", err
	}
	if _, err := a.tx.ExecContext(a.ctx, `INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES (?, ?, ?, ?)
ON CONFLICT (sha256) DO NOTHING`, sha, media, len(b), hopstime.NowMillis()); err != nil {
		return "", failure(addFailed, "adding the picture's row", err)
	}
	return sha, nil
}

// KeptFile is Kept for a picture already in a file (an archive's picture, unpacked into a work folder while
// its fingerprint sha and its size were worked out): its kind is told from its first bytes, and the file is
// copied into the pictures folder as a stream, so nothing is held in memory but those first bytes (Pi Zero,
// tenet 4). An SVG is told by its first keptHeadBytes, as no real one starts with more comment than that.
func (a *Adder) KeptFile(src, sha string, size int64) (string, error) {
	if a.closed {
		return "", failure(addFailed, "adding a picture after its transaction ended", fmt.Errorf("%w: adder used after WithPictures returned", errFaultInHOPS))
	}
	if size == 0 {
		return "", refusedAdd(pictureEmpty, "no bytes")
	}
	head, err := readHead(src, keptHeadBytes)
	if err != nil {
		return "", failure(addFailed, "reading the picture's first bytes", err)
	}
	media := pictureKind(head)
	if !contains(PictureMediaTypes, media) {
		return "", refusedAdd(pictureUnknownKind(backgroundList), "kind "+orNone(media))
	}
	pend, err := a.p.ensureFileWith(sha, media, func(path string) error { return a.p.writeFileFrom(path, src) })
	if pend != nil {
		a.pending = append(a.pending, pend)
	}
	if err != nil {
		return "", err
	}
	if _, err := a.tx.ExecContext(a.ctx, `INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES (?, ?, ?, ?)
ON CONFLICT (sha256) DO NOTHING`, sha, media, size, hopstime.NowMillis()); err != nil {
		return "", failure(addFailed, "adding the picture's row", err)
	}
	return sha, nil
}

// keepOwnFile adds (KeptFile) the picture sha from its own file in the pictures folder, which HOPS has no details of.
// false when there is none that is that picture: a plain file whose bytes have the fingerprint its name says.
func (p *Pictures) keepOwnFile(add *Adder, sha string) (bool, error) {
	for media := range mediaExt {
		path := p.path(sha, media)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
			continue
		}
		if err != nil {
			return false, failure(pictureWriteFailed, "looking for the picture's file", err)
		}
		if !sameBytes(path, sha) {
			slog.Warn("a picture file in HOPS's folder isn't the picture its name says, so a backup that needs it was added without it",
				"component", "backup", "file", filepath.Base(path))
			continue
		}
		if _, err := add.KeptFile(path, sha, info.Size()); err != nil {
			var refused *Refused
			if errors.As(err, &refused) { // not a picture HOPS can use
				continue
			}
			return false, err
		}
		return true, nil
	}
	return false, nil
}

// keptHeadBytes is how much of a picture's file KeptFile reads to tell its kind.
const keptHeadBytes = 1 << 20

func (a *Adder) add(list pictureList, in NewPicture) (*Added, error) {
	if a.closed {
		return nil, failure(addFailed, "adding a picture after its transaction ended", fmt.Errorf("%w: adder used after WithPictures returned", errFaultInHOPS))
	}
	added, pend, err := a.p.add(a.ctx, a.tx, list, in)
	if pend != nil {
		a.pending = append(a.pending, pend)
	}
	return added, err
}

// WithPictures runs fn in one transaction that the door owns: an import, a restore or Discovery's Add
// brings pictures in with add and writes what uses them with tx. If fn returns nil the transaction
// commits; otherwise (or if fn panics) it rolls back. Either way the door then settles every file it
// touched: a file it wrote stays only if a committed picture row needs it. Nothing is left to the
// caller to remember.
//
// fn must use only tx and add, never db itself or a store function that takes db (AddIcon, WhereUsed,
// Sweep, another WithPictures…): HOPS's database has one connection, which fn's transaction holds, so
// such a call would wait for ever. (Telling such a call from another request's, which rightly waits its
// turn, would need to know which goroutine is asking; Go doesn't say, so the rule is written here.)
func (p *Pictures) WithPictures(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx, add *Adder) error) (err error) {
	return p.withPicturesAs(ctx, db, addFailed, "the picture", fn)
}

// withPicturesAs is WithPictures for a larger job (the start-up upgrade): a failure to start or to commit is
// worded as plain (what couldn't be done), its step naming what, never as "couldn't add the picture" (phase
// 2.1 review: a failure seen only at the outer commit is worded as what it is).
func (p *Pictures) withPicturesAs(ctx context.Context, db *sql.DB, plain, what string, fn func(tx *sql.Tx, add *Adder) error) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return failure(plain, "starting to add "+what, err)
	}
	add := &Adder{p: p, ctx: ctx, tx: tx}
	committed := false
	defer func() { // runs on a panic in fn too, which then goes on up
		add.closed = true
		if !committed {
			_ = tx.Rollback() // the error being returned (or the panic) says what failed; the rollback undoes every write
		}
		p.finish(ctx, db, add.pending, committed)
	}()
	if err := fn(tx, add); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return failure(plain, "committing "+what, err)
	}
	committed = true
	return nil
}

// takes is whether the door takes b into list, by what b is: its kind (media), or the refusal add answers. had is
// NewPicture's Had.
func takes(list pictureList, b []byte, had bool) (string, error) {
	if len(b) == 0 {
		return "", refusedAdd(pictureEmpty, "no bytes")
	}
	media := pictureKind(b)
	if media == "" || !contains(list.media, media) {
		return "", refusedAdd(pictureUnknownKind(list), "kind "+orNone(media))
	}
	if media == "image/svg+xml" {
		if err := svgReadable(b); errors.Is(err, errSVGEntities) {
			if !had {
				return "", refusedAdd(pictureSVGEntities, "svg: "+err.Error())
			}
		} else if err != nil {
			return "", refusedAdd(pictureSVGUnreadable, "svg: "+err.Error())
		}
	}
	return media, nil
}

// TakesIcon is nil when the door would take b as an icon of yours, else its refusal (as Adder.Icon would answer),
// so a caller that may leave a picture out (Discovery's Add, a page's own icon) can, before the one save.
func TakesIcon(b []byte) error {
	_, err := takes(iconList, b, false)
	return err
}

// add is the door, inside transaction q. The pending, when not nil, is a file the door touched.
func (p *Pictures) add(ctx context.Context, q querier, list pictureList, in NewPicture) (*Added, *pending, error) {
	var pend *pending
	// How it came in is the caller's to say, never guessed (an "upload" default would put a wrong tag on a
	// found picture): a missing or unknown origin, or one this list never has (a background found by
	// Discovery), is a mistake in HOPS, not in the picture, so a failure, before anything is written.
	if !contains(list.origins, in.AddedBy) {
		return nil, pend, failure(addFailed, "checking how the picture came in",
			fmt.Errorf("%w: how the picture came in is %q, not one of %s for %s", errFaultInHOPS, in.AddedBy, strings.Join(list.origins, ", "), list.table))
	}
	media, err := takes(list, in.Bytes, in.Had)
	if err != nil {
		return nil, pend, err
	}
	sum := sha256.Sum256(in.Bytes)
	sha := hex.EncodeToString(sum[:])

	// The same picture already an entry in this list: use it, and say so. It keeps the origin it FIRST came
	// in with (as today's found pictures: "the first one saved wins"); in.AddedBy is not stored.
	var id int64
	var name string
	err = q.QueryRowContext(ctx, `SELECT id, name FROM `+list.table+` WHERE picture_sha256 = ?`, sha).Scan(&id, &name)
	switch {
	case err == nil:
		pend, err = p.ensureFile(sha, media, in.Bytes)
		if err != nil {
			return nil, pend, err
		}
		return &Added{ID: id, Ref: YoursRef(id), Name: name, Address: picturesAddress(sha, media), Reused: true, Notice: alreadyThere(list, name)}, pend, nil
	case !errors.Is(err, sql.ErrNoRows):
		return nil, pend, failure(addFailed, "looking for the same picture in "+list.table, err)
	}

	if name, err = cleanNameOr(in.Name, refusedAdd); err != nil {
		return nil, pend, err
	}
	ref := in.Category
	if ref == "" {
		ref = list.uploads
		if in.AddedBy == AddedByDiscovery && list.found != "" { // found by Discovery: its own category (owner 2026-11-29)
			ref = list.found
		}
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
	r, err := q.ExecContext(ctx, `INSERT INTO `+list.table+` (picture_sha256, name, category_id, added_by, added_at) VALUES (?, ?, ?, ?, ?)`,
		sha, name, cat, in.AddedBy, now)
	if err != nil {
		return nil, pend, failure(addFailed, "adding the "+list.table+" entry", err)
	}
	if id, err = r.LastInsertId(); err != nil {
		return nil, pend, failure(addFailed, "reading the new entry's number", err)
	}
	var same int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM `+list.table+` WHERE id <> ? AND picture_sha256 IS NOT NULL
  AND lower(name) = lower(?)`, id, name).Scan(&same); err != nil {
		return nil, pend, failure(addFailed, "looking for another "+singular(list)+" with the same name", err)
	}
	a := &Added{ID: id, Ref: YoursRef(id), Name: name, Address: picturesAddress(sha, media)}
	if same > 0 {
		a.SameName = sameNameWords(list, name, same)
	}
	return a, pend, nil
}

// The files the door is working on. inFlight: a file here may have a row that isn't committed yet, so
// neither the sweep nor Check database touches it. gens: how many times an add has touched each file,
// so a decision taken from the database outside filesMu can tell whether an add came between.
var (
	filesMu  sync.Mutex
	inFlight = map[string]int{}    // a picture file's path → how many adds are working on it
	gens     = map[string]uint64{} // a picture file's path → how many times an add has touched it
)

// pending is a picture file an add touched, until its transaction ends.
type pending struct {
	path, sha string
	wrote     bool // the door wrote the file (it wasn't there)
}

// finish settles the files of an add whose transaction has ended (committed or not). A file the door
// wrote for rows that didn't commit is removed, but only when no committed picture row needs it and
// no other add touched it meanwhile; one that can't be removed is a file with no row, which Check
// database lists.
func (p *Pictures) finish(ctx context.Context, db *sql.DB, pend []*pending, committed bool) {
	if p.beforeFinish != nil {
		p.beforeFinish()
	}
	for _, pd := range pend {
		filesMu.Lock()
		g := gens[pd.path]
		// Another add (besides this one) already working on the file may commit after the row check
		// below and be settled before the final turn, unseen by the turn count: keep the file then.
		others := inFlight[pd.path] > 1
		filesMu.Unlock()
		remove := false
		if !committed && pd.wrote && !others {
			var n int
			// Asked outside filesMu (never hold it across a database call), and not cut short by the
			// caller's request going away. If the database can't answer, the file stays: a file with
			// no row is found by Check database; a row whose file was removed by mistake would not be
			// safe.
			err := db.QueryRowContext(context.WithoutCancel(ctx), `SELECT count(*) FROM picture_files WHERE sha256 = ?`, pd.sha).Scan(&n)
			remove = err == nil && n == 0
		}
		if p.finishBeforeLock != nil {
			p.finishBeforeLock()
		}
		filesMu.Lock()
		if inFlight[pd.path]--; inFlight[pd.path] <= 0 {
			delete(inFlight, pd.path)
		}
		if remove && inFlight[pd.path] == 0 && gens[pd.path] == g {
			_ = p.ops.remove(pd.path) // a file left behind has no row: Check database lists it (NoRow)
		}
		filesMu.Unlock()
	}
}

// ensureFile makes sure the picture's file is in the folder, writing it if it isn't, and marks it as
// being worked on. It makes no database call (it holds filesMu).
func (p *Pictures) ensureFile(sha, media string, b []byte) (*pending, error) {
	return p.ensureFileWith(sha, media, func(path string) error { return p.writeFile(path, b) })
}

// ensureFileWith is ensureFile with the writing of the file given (write puts the picture's bytes at path).
func (p *Pictures) ensureFileWith(sha, media string, write func(path string) error) (*pending, error) {
	path := p.path(sha, media)
	filesMu.Lock()
	defer filesMu.Unlock()
	pd := &pending{path: path, sha: sha}
	_, err := p.ops.stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		// The pictures folder can't be used (its place is a file, say): the data folder's words, never "restart
		// HOPS", which doesn't fix it (b12n).
		return nil, failure(pictureWriteFailed, "checking for the picture's file", err)
	}
	// A file already under the picture's name is used only when its bytes are the picture's: one that isn't
	// (damaged, or left half-made by something else) is written again, never trusted by its name.
	if err != nil || !sameBytes(path, sha) {
		if err := write(path); err != nil {
			return nil, err
		}
		pd.wrote = true
	}
	inFlight[path]++
	gens[path]++
	return pd, nil
}

// sameBytes: the file at path holds exactly the bytes whose fingerprint is sha (false when it can't be read).
func sameBytes(path, sha string) bool {
	got, err := fileSHA256(path)
	return err == nil && got == sha
}

// writeFile writes b to path through a temporary file in the same folder, renamed into place once it
// is whole, so a picture's name never holds half a file. A failure removes the temporary file.
func (p *Pictures) writeFile(path string, b []byte) error {
	return p.writeFileWith(path, func(f *os.File) error {
		n, err := p.ops.write(f, b)
		if err == nil && n != len(b) {
			err = fmt.Errorf("wrote %d of %d bytes", n, len(b))
		}
		return err
	})
}

// writeFileFrom is writeFile from the file at src, copied as a stream: nothing is held in memory but a
// small buffer (a big background from a backup file, on a Pi Zero: tenet 4).
func (p *Pictures) writeFileFrom(path, src string) error {
	return p.writeFileWith(path, func(f *os.File) error {
		in, err := os.Open(src) // #nosec G304 -- a picture HOPS unpacked into its own work folder
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }() // read only
		_, err = io.Copy(f, in)
		return err
	})
}

// addingTempPrefix starts the name of the temporary file a picture is written to in the pictures folder before it
// takes its own name (one HOPS stopped while writing is named by Check database, and swept at the next start:
// ownTemps, SweepBackupTemps).
const addingTempPrefix = ".adding-"

// writeFileWith is writeFile with the filling of the temporary file given.
func (p *Pictures) writeFileWith(path string, fill func(f *os.File) error) error {
	if err := p.ops.mkdirAll(p.dir, 0o755); err != nil { // #nosec G301 -- pictures are served to the browser; not secret
		return failure(pictureWriteFailed, "making the pictures folder", err)
	}
	f, err := p.ops.createTemp(p.dir, addingTempPrefix+"*")
	if err != nil {
		return failure(pictureWriteFailed, "starting the picture's file", err)
	}
	tmp := f.Name()
	fail := func(step string, err error) error {
		_ = f.Close()         // already failing; the error returned says why
		_ = p.ops.remove(tmp) // a leftover is swept and said at the next start (SweepBackupTemps)
		return failure(pictureWriteFailed, step, err)
	}
	if err := fill(f); err != nil {
		return fail("writing the picture's file", err)
	}
	if err := f.Sync(); err != nil {
		return fail("writing the picture's file to disk", err)
	}
	if err := f.Close(); err != nil {
		_ = p.ops.remove(tmp) // a leftover is swept and said at the next start (SweepBackupTemps)
		return failure(pictureWriteFailed, "closing the picture's file", err)
	}
	if err := p.ops.rename(tmp, path); err != nil {
		_ = p.ops.remove(tmp) // a leftover is swept and said at the next start (SweepBackupTemps)
		return failure(pictureWriteFailed, "putting the picture's file in place", err)
	}
	// The folder too, so a power cut (a Pi on an SD card) can't lose the file after its row commits.
	if err := p.ops.syncDir(p.dir); err != nil {
		_ = p.ops.remove(path) // its row isn't written yet; a file left behind is listed by Check database
		return failure(pictureWriteFailed, "writing the pictures folder to disk", err)
	}
	return nil
}

// PictureKind is what a picture's bytes are (its media type), told from its first bytes as the door tells it; ""
// for anything the door doesn't take.
func PictureKind(b []byte) string { return pictureKind(b) }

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

// svgText is b without its byte order mark, and as UTF-8 when that mark says it is UTF-16 (R05-3): what isSVG and
// svgReadable read. A picture's own bytes are always the ones kept.
func svgText(b []byte) []byte {
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(b, []byte("\xff\xfe")):
		order = binary.LittleEndian
	case bytes.HasPrefix(b, []byte("\xfe\xff")):
		order = binary.BigEndian
	default:
		return bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	}
	units := make([]uint16, 0, len(b)/2)
	for b = b[2:]; len(b) > 1; b = b[2:] {
		units = append(units, order.Uint16(b))
	}
	return []byte(string(utf16.Decode(units)))
}

// isSVG: an SVG picture's text starts (after an XML declaration, comments and white space) with <svg.
func isSVG(b []byte) bool {
	s := svgText(b)
	for {
		s = bytes.TrimLeft(s, " \t\r\n")
		switch {
		case bytes.HasPrefix(s, []byte("<?xml")), bytes.HasPrefix(s, []byte("<!--")), bytes.HasPrefix(s, []byte("<!DOCTYPE svg")):
			end := []byte(">")
			if bytes.HasPrefix(s, []byte("<!--")) {
				end = []byte("-->")
			} else if open, close := bytes.IndexByte(s, '['), bytes.IndexByte(s, '>'); bytes.HasPrefix(s, []byte("<!DOCTYPE")) && open >= 0 && open < close {
				// A DOCTYPE with declarations of its own ([…]): still an SVG, and svgReadable checks them.
				end = []byte("]")
			}
			i := bytes.Index(s, end)
			if i < 0 {
				return false
			}
			s = s[i+len(end):]
			if bytes.Equal(end, []byte("]")) {
				if s = bytes.TrimLeft(s, " \t\r\n"); !bytes.HasPrefix(s, []byte(">")) {
					return false
				}
				s = s[1:]
			}
		default:
			return bytes.HasPrefix(s, []byte("<svg")) && len(s) > 4 && strings.ContainsRune(" \t\r\n>", rune(s[4]))
		}
	}
}

// errSVGEntities: the SVG declares entities of its own (HOPS doesn't accept them; the words say what to do).
var errSVGEntities = errors.New("the SVG declares its own entities")

// xmlVersion11 is the start of an SVG that says it is XML 1.1, up to the 1 that makes it so.
var xmlVersion11 = regexp.MustCompile(`^(\s*<\?xml\s+version\s*=\s*["']1\.)1`)

// svgReadable: an SVG's text is one well-formed <svg> picture (strict XML, no name (entity) but XML's and those it
// declares itself, nothing but comments and white space after it), so a browser can draw it. isSVG only looked at its
// start. Its start may be one an older drawing program wrote, which browsers take and Go's reader doesn't (A05-1): a byte
// order mark, XML 1.1, or an encoding other than UTF-8.
func svgReadable(b []byte) error {
	return svgPicture(xmlVersion11.ReplaceAll(svgText(b), []byte("${1}0")), nil)
}

// svgPicture is svgReadable's check of text; shown is what the reader puts in place of each name declared so far (none
// for a file; for the text of one of its names, those checked before it).
func svgPicture(text []byte, shown map[string]string) error {
	d := xml.NewDecoder(bytes.NewReader(text))
	d.Strict = true
	d.Entity = shown
	encoded, begun := false, false // the encoding was named; the DOCTYPE or the picture has begun
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) {
		// Only once, at its start: Go's reader would read the rest again each time, its letters doubled each time.
		if encoded || begun {
			return nil, errors.New("the encoding named again, or after the start")
		}
		encoded = true
		var err error
		text, err = eachByteACharacter(in)
		return bytes.NewReader(text), err
	}
	depth, roots := 0, 0
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			if depth != 0 || roots != 1 {
				return errors.New("the picture's text ends before it is complete")
			}
			return nil
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.Directive:
			if bytes.Contains(t, []byte("<!ENTITY")) {
				if begun {
					return errors.New("names declared after the start")
				}
				names, err := svgNamesOf(t)
				if err != nil {
					return err
				}
				if _, err := names.writtenOut(text, nil); err != nil {
					return err
				}
				d.Entity = names.shown
			}
			begun = true
		case xml.StartElement:
			begun = true
			if depth == 0 {
				if roots++; roots > 1 || t.Name.Local != "svg" {
					return fmt.Errorf("a second or non-svg top element <%s>", t.Name.Local)
				}
			}
			depth++
			for _, a := range t.Attr {
				if d.Entity != nil && strings.Contains(a.Value, svgNamePart) {
					return fmt.Errorf("a part of a picture in the setting %s", a.Name.Local)
				}
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(t)) > 0 {
				return errors.New("text outside the picture")
			}
		}
	}
}

// eachByteACharacter reads the text of an SVG that names an encoding, whichever it is, as one character for each byte:
// enough to check how the SVG is built, all svgReadable does (its letters are never used, and its own bytes are kept).
func eachByteACharacter(in io.Reader) ([]byte, error) {
	b, err := io.ReadAll(in)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(b)+len(b)/8)
	for _, c := range b {
		out = utf8.AppendRune(out, rune(c))
	}
	return out, nil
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

// PictureServed: an icon or background of yours uses the picture sha (what /pictures/ serves; a picture kept only for
// a backup isn't served, owner 2026-12-05).
func PictureServed(ctx context.Context, q querier, sha string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM icons WHERE picture_sha256 = ?) OR
  EXISTS (SELECT 1 FROM backgrounds WHERE picture_sha256 = ?)`, sha, sha).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("looking up whether a picture is in use: %w", err)
	}
	return n == 1, nil
}
