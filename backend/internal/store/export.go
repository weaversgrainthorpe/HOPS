package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The export file (design §4.4, decision 17): one JSON file that mirrors the model. It carries the dashboards'
// trees, the icon and background entries they use (with their names and categories), the categories those
// entries are in, and the bytes of every picture of yours among them, by fingerprint. A built-in is written by
// its key only, never its picture. The "yours:<id>" pointers in the file (in the trees, the entries and the
// categories) are local to the file: an import gives each one a fresh id.

// ExportFormat and ExportVersion are the file's two markers: what it is, and its one version number.
const (
	ExportFormat  = "hops"
	ExportVersion = 1
)

// ExportScope is what an export holds: every dashboard (DashboardID empty) or the one with that id.
type ExportScope struct {
	DashboardID string
}

// Export is the export file.
type Export struct {
	Format     string `json:"format"`
	Version    int    `json:"version"`
	ExportedAt string `json:"exportedAt"` // UTC, with a Z (tenet 13)
	// ExportContent is written inside "content", never at the top: HOPS 2.2.1 takes any JSON file with a top-level
	// "dashboards" as its own and would misread this one, so it refuses it as a file it can't read instead.
	ExportContent `json:"content"`
}

// ExportContent is what the export file carries: its lists, inside the file's "content".
type ExportContent struct {
	Dashboards           []*Dashboard             `json:"dashboards"`
	Icons                []ExportEntry            `json:"icons"`
	Backgrounds          []ExportEntry            `json:"backgrounds"`
	IconCategories       []ExportCategory         `json:"iconCategories"`
	BackgroundCategories []ExportCategory         `json:"backgroundCategories"`
	Pictures             map[string]ExportPicture `json:"pictures"` // fingerprint (sha256) → the picture's bytes in base64
}

// ExportEntry is one icon or background the file's dashboards (or its categories) use.
type ExportEntry struct {
	Ref  string `json:"ref"`            // a built-in's key, or "yours:<id>" (local to the file)
	Name string `json:"name,omitempty"` // yours always; a built-in's only if changed
	// Colour: a built-in set icon's colour in a file an earlier 3.2 export wrote. HOPS no longer keeps one (an icon
	// was only ever shown in its own colours), so an import reads it only to say, once, that it wasn't kept; an
	// export never writes it (Task 5.A3c, owner 2026-12-20).
	Colour string `json:"color,omitempty"`
	// Category is the category's ref (a built-in category's key or "yours:<id>"): yours always; a built-in's
	// only if changed.
	Category string `json:"category,omitempty"`
	// Picture and MediaType: a picture of yours's fingerprint and kind; its bytes are Pictures[Picture]
	// unless it is in the export's Missing list.
	Picture   string `json:"picture,omitempty"`
	MediaType string `json:"mediaType,omitempty"`
}

// ExportCategory is one category an entry in the file is in.
type ExportCategory struct {
	Ref  string `json:"ref"`            // a built-in category's key, or "yours:<id>" (local to the file)
	Name string `json:"name,omitempty"` // yours always; a built-in's only if changed
	Icon string `json:"icon,omitempty"` // "none", a built-in icon's key or "yours:<id>"; absent = nothing chosen
}

// Exported is what ExportFile made: the file, and every picture of yours it uses whose bytes HOPS couldn't put
// in it (R2: never dropped quietly; the caller tells the admin).
type Exported struct {
	File    *Export
	Missing []MissingPicture
}

// MissingPicture is a picture of yours the file uses but doesn't carry: its entry is in the file, its bytes
// aren't.
type MissingPicture struct {
	List    string // "icons" or "backgrounds"
	Ref     string // the entry's ref in the file
	Name    string // the entry's name
	Picture string // its fingerprint
	Reason  string // plain: MissingGone, MissingUnreadable or MissingChanged
}

// Why a picture's bytes aren't in the file, in plain words.
const (
	MissingGone       = "the file is missing from the data folder"
	MissingUnreadable = "could not be read"
	MissingChanged    = "the file in the data folder isn't the picture HOPS saved: it has been changed or damaged"
)

// exportFailed is the plain words of an export that couldn't be made.
const exportFailed = "couldn't export the dashboards. Try again; if it keeps happening, restart HOPS from " +
	"Settings › Global settings"

// exportNoDashboard is the plain words of an export of a dashboard that isn't there.
const exportNoDashboard = "couldn't export the dashboard: it isn't there; it may have been deleted. Reload the page " +
	"and choose it again"

// ExportFile builds the export file for scope from the tables, in one read transaction (so a save in between can't
// give a mixed file), and the pictures of yours from pics. at is the moment of the export. Reading never writes.
func ExportFile(ctx context.Context, db *sql.DB, pics *Pictures, scope ExportScope, at time.Time) (*Exported, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, failure(exportFailed, "starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep
	index, err := readIndex(ctx, tx)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range index {
		if scope.DashboardID == "" || e.ID == scope.DashboardID {
			ids = append(ids, e.ID)
		}
	}
	if scope.DashboardID != "" && len(ids) == 0 {
		return nil, &Failure{What: exportNoDashboard, Technical: "no dashboard " + trunc(scope.DashboardID), Err: ErrNoDashboard}
	}
	file := &Export{Format: ExportFormat, Version: ExportVersion, ExportedAt: hopstime.Stamp(at), ExportContent: ExportContent{
		Dashboards: []*Dashboard{}, Icons: []ExportEntry{}, Backgrounds: []ExportEntry{},
		IconCategories: []ExportCategory{}, BackgroundCategories: []ExportCategory{}, Pictures: map[string]ExportPicture{}}}
	icons, backgrounds := map[int64]bool{}, map[int64]bool{}
	for _, id := range ids {
		tree, st, err := assemble(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		file.Dashboards = append(file.Dashboards, tree.Dashboard)
		for _, i := range st.icons {
			icons[i] = true
		}
		for _, b := range st.pictures {
			backgrounds[b] = true
		}
	}
	x := &exporter{ctx: ctx, q: tx, file: file, iconCats: map[int64]*exportCat{}, bgCats: map[int64]*exportCat{},
		iconDone: map[int64]bool{}}
	for id := range backgrounds {
		if err := x.entry(backgroundList, id); err != nil {
			return nil, err
		}
	}
	// Icons: those the dashboards use and those of the backgrounds' categories, then any a category in the file has,
	// until no new one appears (a category's icon is in a category too).
	todo := append(sortedIDs(icons), x.newIcons...)
	x.newIcons = nil
	for len(todo) > 0 {
		id := todo[0]
		todo = todo[1:]
		if x.iconDone[id] {
			continue
		}
		x.iconDone[id] = true
		if err := x.entry(iconList, id); err != nil {
			return nil, err
		}
		todo = append(todo, x.newIcons...)
		x.newIcons = nil
	}
	sortEntries(file.Icons)
	sortEntries(file.Backgrounds)
	file.IconCategories = sortedCats(x.iconCats)
	file.BackgroundCategories = sortedCats(x.bgCats)

	out := &Exported{File: file}
	for _, l := range []struct {
		name    string
		entries []ExportEntry
	}{{"backgrounds", file.Backgrounds}, {"icons", file.Icons}} {
		for _, e := range l.entries {
			if e.Picture == "" {
				continue
			}
			if _, done := file.Pictures[e.Picture]; done {
				continue
			}
			path, size, reason := pics.checkPicture(e.Picture, e.MediaType)
			if reason != "" {
				out.Missing = append(out.Missing, MissingPicture{List: l.name, Ref: e.Ref, Name: e.Name, Picture: e.Picture, Reason: reason})
				continue
			}
			// Its file, not its bytes: they are read again as the file is written (WriteExport), one picture at a
			// time, so an export of every picture never holds them all in memory (Task 5.A7).
			file.Pictures[e.Picture] = ExportPicture{file: path, sha: e.Picture, size: size}
		}
	}
	return out, nil
}

// exporter gathers the entries and categories an export uses, reading each row once.
type exporter struct {
	ctx      context.Context
	q        querier
	file     *Export
	iconCats map[int64]*exportCat
	bgCats   map[int64]*exportCat
	iconDone map[int64]bool
	newIcons []int64 // icons a category added to the file needs, still to read
}

// exportCat is a category in the file, with its place among yours (built-ins have none).
type exportCat struct {
	cat      ExportCategory
	position sql.NullInt64
}

// entry adds the icon or background row id of list to the file, with its category.
func (x *exporter) entry(list pictureList, id int64) error {
	what := "an icon"
	if list.table == "backgrounds" {
		what = "a background"
	}
	var key, name, sha, media sql.NullString
	var cat sql.NullInt64
	err := x.q.QueryRowContext(x.ctx, `SELECT e.builtin_key, e.name, e.category_id, e.picture_sha256, pf.media_type
FROM `+list.table+` e LEFT JOIN picture_files pf ON pf.sha256 = e.picture_sha256 WHERE e.id = ?`, id).
		Scan(&key, &name, &cat, &sha, &media)
	if err != nil {
		return failure(exportFailed, fmt.Sprintf("reading %s (row %d)", what, id), err)
	}
	e := ExportEntry{Ref: pictureRef(key, id), Name: name.String, Picture: sha.String, MediaType: media.String}
	if cat.Valid {
		if e.Category, err = x.category(list, cat.Int64); err != nil {
			return err
		}
	}
	if list.table == "backgrounds" {
		x.file.Backgrounds = append(x.file.Backgrounds, e)
	} else {
		x.file.Icons = append(x.file.Icons, e)
	}
	return nil
}

// category adds category row id of list's category table to the file (once), and is its ref.
func (x *exporter) category(list pictureList, id int64) (string, error) {
	cats := x.iconCats
	if list.table == "backgrounds" {
		cats = x.bgCats
	}
	if c, done := cats[id]; done {
		return c.cat.Ref, nil
	}
	var key, name, choice, iconKey sql.NullString
	var iconID, position sql.NullInt64
	err := x.q.QueryRowContext(x.ctx, `SELECT c.builtin_key, c.name, c.icon_choice, c.icon_id, ic.builtin_key, c.position
FROM `+list.categories+` c LEFT JOIN icons ic ON ic.id = c.icon_id WHERE c.id = ?`, id).
		Scan(&key, &name, &choice, &iconID, &iconKey, &position)
	if err != nil {
		return "", failure(exportFailed, fmt.Sprintf("reading a category of %s (row %d)", list.categories, id), err)
	}
	c := &exportCat{cat: ExportCategory{Ref: pictureRef(key, id), Name: name.String, Icon: iconRef(choice, iconKey, iconID)},
		position: position}
	cats[id] = c
	if iconID.Valid && !x.iconDone[iconID.Int64] {
		x.newIcons = append(x.newIcons, iconID.Int64)
	}
	return c.cat.Ref, nil
}

// checkPicture is the file of picture sha in the pictures folder and its size, once its bytes are checked to be
// the picture (read through, never kept), or why it can't be had (plain words).
func (p *Pictures) checkPicture(sha, media string) (string, int64, string) {
	path := p.path(sha, media)
	f, err := os.Open(path) // #nosec G304 -- a picture's file in HOPS's own pictures folder, named by its fingerprint
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", 0, MissingGone
	case err != nil:
		return "", 0, MissingUnreadable
	}
	defer func() { _ = f.Close() }() // read only
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, MissingUnreadable
	}
	if hex.EncodeToString(h.Sum(nil)) != sha {
		return "", 0, MissingChanged
	}
	return path, n, ""
}

func sortedIDs(m map[int64]bool) []int64 {
	out := make([]int64, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Slice(out, func(a, b int) bool { return out[a] < out[b] })
	return out
}

func sortEntries(es []ExportEntry) {
	sort.Slice(es, func(a, b int) bool { return es[a].Ref < es[b].Ref })
}

// sortedCats is the categories in the file: the built-ins by key, then yours in their order.
func sortedCats(m map[int64]*exportCat) []ExportCategory {
	all := make([]*exportCat, 0, len(m))
	for _, c := range m {
		all = append(all, c)
	}
	sort.Slice(all, func(a, b int) bool {
		x, y := all[a], all[b]
		if x.position.Valid != y.position.Valid {
			return !x.position.Valid
		}
		if x.position.Valid {
			return x.position.Int64 < y.position.Int64
		}
		return x.cat.Ref < y.cat.Ref
	})
	out := make([]ExportCategory, len(all))
	for i, c := range all {
		out[i] = c.cat
	}
	return out
}
