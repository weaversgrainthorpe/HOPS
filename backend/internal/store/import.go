package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// The import of an export file (design §4.4, decision 17; phase 3.9 b3): the file's dashboards are ADDED as new
// dashboards, beside the ones here, in one transaction (all or nothing). The rules:
//   - Dashboards, tabs, folders and tiles get fresh ids. A dashboard whose name or address is taken here gets the
//     Sample's clash rule (sampleplace.SampleTaken.Place): "Home (2)" at /home-2, then "(3)" and so on. They go after
//     the dashboards here, in the file's order, at revision 1.
//   - A picture of yours comes in through the door (Adder): its bytes must be its fingerprint, or the file is
//     refused as damaged. The same picture already in that list here IS that entry (the door's rule, one entry per
//     picture): it keeps its own name and category. A new one gets the file's name and category.
//   - A category of yours in the file is the category of yours here with the same name (any case), which keeps its
//     own icon; else it is added, last in the list, with the file's name and icon. Only the categories a new entry
//     (or a built-in's change, below) needs are added or used.
//   - A built-in comes by its key, never its picture. Its name and category from the file are given to it when this
//     HOPS has it as HOPS's own; when the admin changed it here, theirs is kept and the result says so.
//   - An entry whose picture's bytes aren't in the file (an export lists those as missing) and isn't here either is
//     never imported quietly: what used it shows the plain icon or loses that background, and the result names it.
//   - The file's "yours:<id>" pointers are local to the file; each points at the row the import made or used.
// An older file (phase 3.9 b4) comes in through the same door: HOPS 2's dashboards, or a 3.0 or 3.1 "hops-export"
// file (one at a layout no release wrote is refused: import_old.go). It is converted by ConvertAny, the one-off conversion the upgrade uses (no converter of its own), with the
// pictures inside the file brought in through the door, then saved as above; the conversion's lines come back in
// Changes. A Homer, Dashy or Heimdall file is first made into the HOPS 2 dashboards it holds by package converters
// (converters.Import, which then calls this). The admin's choice for each dashboard (Add, Replace, Keep both, Skip)
// and the preview that offers them are in import_choices.go; outside pictures (b6) are not this function's.

// Imported is what an import added, for the result list.
type Imported struct {
	Dashboards           []DashboardImported
	Icons, Backgrounds   ImportedNames // the entries of yours: added, or the same picture already here used
	IconCategories       ImportedNames // the categories of yours: added, or the one here with the same name used
	BackgroundCategories ImportedNames
	// Missing: entries whose picture wasn't in the file (nor here), left out, and how many places used them.
	Missing []ImportMissing
	// KeptHere: built-ins the admin changed here differently from the file: kept as they are here.
	KeptHere []ImportKept
	// Changes: what the conversion of an older file changed (as the upgrade lists it), in its order; none for an
	// export of this HOPS.
	Changes []Change
	// V2Settings: HOPS 2's settings in a HOPS 2 file that HOPS 3 doesn't have (configdoc.V2GlobalsNotCarried, read
	// from the whole file, skipped dashboards' too), in its order; the import words them itself (V2SettingWords with
	// V2SettingsFrom.Imported), never in Changes. None for other files.
	V2Settings []configdoc.V2Global
	// Skipped: the names (as the file has them, or as the import would name one with none) of the dashboards skipped, in the file's order.
	Skipped []string
	// UnknownCategories: categories the file uses that this HOPS doesn't have (a newer HOPS's built-ins): the entries
	// in them came in without that category (a new entry of yours is in Uploads).
	UnknownCategories []ImportUnknownCategory
	// CategoriesWithoutIcon: categories the import added whose icon is a built-in this HOPS doesn't have: added with
	// no icon.
	CategoriesWithoutIcon []ImportCategoryNoIcon
	// Removal: the pictures an older file held at other websites, or that it named but didn't carry, as the import
	// handled them (import_pictures.go): how many it copied in (CopiedIcons, CopiedBackgrounds; each also a line in
	// Changes), and each it removed, with why (Reason, one of RemovalReasons) and every place it was used, as recorded
	// on Settings › Database › Removed pictures (ID; 0 when only copies were made, which writes no record). nil when
	// there were none.
	Removal *Removal
	// IconsMatched: the tiles Auto-match icons gave an icon (ImportOptions.MatchIcons). IconMatchFailed: why it
	// couldn't run (technical; "" when it ran or wasn't asked for): the import went ahead without it.
	IconsMatched    int
	IconMatchFailed string
	// Counts: what the import brought in, as the file had it (before Auto-match icons): the preview's count of the
	// dashboards not skipped (ImportCounts).
	Counts ImportCounts
	// Secrets: the places on the dashboards brought in whose addresses lost a password or key as the file was read
	// (import_secrets.go); none were kept.
	Secrets ImportSecrets
	// Addresses: the tiles and away addresses on the dashboards brought in that were left out, because a save
	// refuses them (import_addresses.go); none were stored.
	Addresses ImportAddresses
	// CopiesLeft: HOPS's own temporary copies of those pictures (in the data folder) it couldn't remove afterwards
	// (technical; "" when none). The import itself went as the rest of the result says.
	CopiesLeft string
	// PicturesUnused: an older file's pictures nothing imported uses, by their file names, sorted: not brought in.
	PicturesUnused []string
	// FilePictures: an older file's pictures the dashboards imported use that couldn't be added (not in the file, or
	// its copy unusable), each with where it was used, in the import's own words (ImportFilePicture.Line).
	FilePictures []ImportFilePicture
	// PicturesUnreadable: an older file's pictures couldn't be read at all, so none came in; MissingListDamaged: its
	// list of the pictures the exporting HOPS couldn't include is damaged, so HOPS can't say which they are. With
	// PicturesUnreadable, FilePictures still names each picture removed, but the one line for the whole file is what
	// the reader is told.
	PicturesUnreadable, MissingListDamaged bool
}

// ImportUnknownCategory is a category the file uses that this HOPS doesn't have.
type ImportUnknownCategory struct {
	List    string // "icons" or "backgrounds"
	Name    string // its name in the file (its key when the file doesn't name it)
	Key     string
	Entries int // the entries that came in without it
}

// ImportCategoryNoIcon is a category added without its icon, a built-in this HOPS doesn't have.
type ImportCategoryNoIcon struct {
	List string // "icons" or "backgrounds"
	Name string // the category's name here
	Icon string // the icon's key in the file
}

// DashboardImported is one dashboard the import added or replaced.
type DashboardImported struct {
	ID, Name, Path string
	Usual          string // its name in the file: not Name when the clash rule renamed it
	// UsualPath: its address in the file, not Path when the clash rule moved it; ImportTaken: why its own name and
	// address weren't kept.
	UsualPath string
	ImportTaken
	// Did: ImportAdd, ImportKeepBoth or ImportReplace (with no choices, every one is ImportAdd).
	Did ImportDo
	// Replaced: for ImportReplace, the name the replaced dashboard had here.
	Replaced      string
	Tabs, Folders int
	Tiles         int // links, notes and scripts, at any depth
}

// ImportedNames is the names of what an import added and of what it used that was already here.
type ImportedNames struct {
	Added, Reused []string
	// AddedTo: for pictures, the names of the categories those added went to, each once; none when all went to Uploads.
	AddedTo []string
}

// ImportMissing is an entry the import left out because its picture wasn't in the file.
type ImportMissing struct {
	List string // "icons" or "backgrounds"
	Name string // its name in the file (nameInFile)
	// Key: a built-in this HOPS doesn't have (a newer HOPS's): its key; "" for a picture of yours not in the file.
	Key string
	// Refusal: the picture was in the file, but an upload's checks refused it: why, in the upload's words.
	Refusal string
	Uses    int // tabs, folders, tiles, backgrounds and categories that used it (now without it)
	Tiles   int // how many of them were a tile's icon (LostIconPlaces)
	// LookLost: a tab or note that used it had an icon background or icon opacity, removed with the icon (NoIconDrawn).
	LookLost bool
}

// ImportKept is a built-in whose name or category here (the admin's) differs from the file's: kept.
type ImportKept struct {
	List string // "icons" or "backgrounds"
	Ref  string // its key
	Name string // its name here
}

// The plain words of an import that couldn't be done. Nothing is changed in any of them.
const (
	importFailed = "couldn't import the file, nothing was changed. Try again; if it keeps happening, restart HOPS " +
		"from Settings › Global settings"
	importNotHOPS = "couldn't import: HOPS can't read this kind of file. Choose a HOPS export, or a Homer, Dashy or " +
		"Heimdall file, then try again"
	importNewer   = "couldn't import: this file was made by a newer HOPS. Update this HOPS, then import the file again"
	importEmpty   = "not imported: HOPS found no dashboards in this file. Choose a HOPS export, or a Homer, Dashy or Heimdall file, and import that"
	importDamaged = "couldn't import: the file is damaged, nothing was changed. Export the dashboards again, then " +
		"import that file"
	importRefusedStart = "couldn't import the file, nothing was changed: "
	// importPictureWriteFailed is the import that failed because HOPS couldn't write one of the file's pictures into
	// its data folder (the door's pictureWriteFailed): the one data-folder sentence, never "restart HOPS", which
	// doesn't make the folder writable (controller, b12n; tenet 12). Only for that cause.
	importPictureWriteFailed = "couldn't import the file, nothing was changed: HOPS couldn't save a picture from the " +
		"file in its data folder. " + plainerr.DataFolderCheckSentence + ", then try again"
)

// pictureWriteFailure is whether f is the door's failure to write a picture into the data folder (either form: the
// room advice replaces the data-folder sentence when the disk is full).
func pictureWriteFailure(f *Failure) bool {
	return f.What == pictureWriteFailed || f.What == plainerr.RoomWhenFull(pictureWriteFailed, f.Err)
}

func importRefused(what, detail string) *Refused { return &Refused{What: what, Technical: detail} }

// conflict marks r as a clash with what is stored here now (Refused.Conflict).
func (r *Refused) conflict() *Refused { r.Conflict = true; return r }

// ImportFile brings in the dashboards of the file b (an export of this HOPS, or an older file: above) to db as opts
// says (import_choices.go; the zero value adds them all), with the pictures of yours they use through pics.
func ImportFile(ctx context.Context, db *sql.DB, pics *Pictures, b []byte, opts ImportOptions) (*Imported, error) {
	file, old, secrets, err := readAnyFile(b)
	if err != nil {
		return nil, err
	}
	// The pictures at other websites are fetched now, before the transaction (import_pictures.go); with no way to
	// fetch given, none is, and each is removed and listed.
	var outside *OutsideCopies
	if old != nil && opts.Fetch != nil {
		addrs, err := outsideToFetch(old, opts.Choices)
		if err != nil {
			var cr *ConvertRefusal
			if errors.As(err, &cr) { // an import's words, never the start-up upgrade's
				return nil, convertImportRefused(cr)
			}
			return nil, err
		}
		outside = copyOutsideForImport(ctx, filepath.Dir(pics.Dir()), addrs, opts.Fetch)
	}
	var out *Imported
	err = pics.withPicturesAs(ctx, db, importFailed, "the import", func(tx *sql.Tx, add *Adder) error {
		im := &importer{ctx: ctx, q: tx, add: add, file: file, now: hopstime.NowMillis(), opts: opts,
			out:     &Imported{Secrets: onlyChosenSecrets(secrets, opts.Choices)}, // before nameAsHere, which renames them
			outside: outside, offered: map[string]*outsideCopy{}, made: map[string]madeID{}}
		im.startMatching() // before the file's own icons are added: the library as it is here
		run := im.run
		if old != nil {
			run = func() error { return im.runOld(old) }
		}
		if err := run(); err != nil {
			return err
		}
		out = im.out
		return nil
	})
	if err != nil {
		_ = outside.Close() // its temporary files in the data folder; the import's own failure is what is said
	}
	if err != nil {
		var f *Failure
		if errors.As(err, &f) && pictureWriteFailure(f) {
			return nil, &Failure{What: plainerr.RoomWhenFull(importPictureWriteFailed, f.Err), Technical: technicalOf(err), Err: err}
		}
		if errors.As(err, &f) && f.What != importFailed {
			// The import's own words, whatever step failed (a save's "reload the page" would be wrong here).
			return nil, &Failure{What: importFailed, Technical: technicalOf(err), Err: err}
		}
		var r *Refusal
		if errors.As(err, &r) {
			return nil, importRefusal(r)
		}
		var cr *ConvertRefusal
		if errors.As(err, &cr) {
			return nil, convertImportRefused(cr)
		}
		return nil, err
	}
	if err := outside.Close(); err != nil {
		out.CopiesLeft = err.Error() // the import went ahead; the result says these copies are left
	}
	return out, nil
}

// importRefusal is a save's refusal of a dashboard in the file, in an import's words: the facts only (a save's "reload
// the page and make the change again" is for an editor; there is none at an import) and what to do with the file.
func importRefusal(r *Refusal) *Refusal {
	return &Refusal{Problems: factsOnly(r.Problems), start: importRefusedStart, end: ". " + importOtherFile}
}

// importOtherFile ends the refusal of an older file HOPS can't convert.
const importOtherFile = "Choose another file, or export the dashboards again from the HOPS they came from, then import that file"

// convertImportRefused is the conversion's refusal of an older file in an import's words: its reasons and what to do,
// and, when HOPS's check had more to say than the reader needs, that Settings › Logs has it (the import logs
// Technical with the refusal).
func convertImportRefused(cr *ConvertRefusal) *Refused {
	if cr.HOPSFault {
		return importRefused(importRefusedStart+ownCheckFound+". "+ownCheckFileFault, cr.Detail())
	}
	reasons := cr.reasons()
	if cr.from != "" { // the file's, never "your data": an import's own words (wording round W2)
		reasons = "HOPS couldn't convert this " + cr.from + " file to the form it uses now"
	}
	next := importOtherFile
	if cr.atImport != "" {
		next = cr.atImport
	}
	what := importRefusedStart + reasons + ". " + next
	if cr.Detail() != "" {
		what += ". " + plainerr.LogsHaveReason
	}
	return importRefused(what, cr.Detail())
}

// ExportPicture is one picture's bytes in an export file, written as base64. An import reads it straight into its
// bytes, without first keeping the base64 as text beside them: a file near Largest import is mostly its pictures,
// and the text copy was what took a small machine past its memory (Task 5.A5b, pen test C3). Base64 that doesn't
// read is kept as notBase64, and only a picture something uses refuses the file for it, as before. It is here, with
// the reading of an export file, as the store keeps JSON to the files that read or write a file that travels
// (no_json_guard_test.go).
//
// An export's picture is its file instead (file, sha, size: ExportFile checked it), read only as the file is written
// (WriteExport), one picture at a time: a 148 MB export of every picture, made whole in memory beside all their
// bytes, took HOPS to 862 MB, past a Pi Zero's memory (Task 5.A7).
type ExportPicture struct {
	bytes     []byte
	notBase64 error
	file      string // an export's picture: its file in the pictures folder
	sha       string // and its fingerprint,
	size      int64  // and its size, as ExportFile checked them
}

// exportStopped is the plain words of an export that stopped partway through being written.
const exportStopped = "couldn't finish the export: it stopped partway, so no file was saved. Export again; if it " +
	"keeps happening, restart HOPS from Settings › Global settings"

// load is the picture's bytes: an export's read from its file again, and checked to be still the picture.
func (p ExportPicture) load() ([]byte, error) {
	if p.file == "" {
		return p.bytes, nil
	}
	b, err := os.ReadFile(p.file) // #nosec G304 -- a picture's file in HOPS's own pictures folder, named by its fingerprint
	if err != nil {
		return nil, failure(exportStopped, "reading picture "+trunc(p.sha)+" again to write it", err)
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != p.sha || int64(len(b)) != p.size {
		return nil, failure(exportStopped, "picture "+trunc(p.sha)+"'s file changed after the export checked it", nil)
	}
	return b, nil
}

// MarshalJSON writes the bytes as base64 (the standard alphabet, padded), as every export has.
func (p ExportPicture) MarshalJSON() ([]byte, error) {
	b, err := p.load()
	if err != nil {
		return nil, err
	}
	return json.Marshal(b)
}

// writtenSize is how many bytes the picture takes in the file: its base64 in quotes, or null for none.
func (p ExportPicture) writtenSize() int64 {
	switch {
	case p.file != "":
		return 2 + int64(base64.StdEncoding.EncodedLen(int(p.size)))
	case p.bytes == nil:
		return int64(len("null"))
	default:
		return 2 + int64(base64.StdEncoding.EncodedLen(len(p.bytes)))
	}
}

// The export file as json.MarshalIndent(file, "", "  ") makes it, written as it goes (WriteExport): everything but
// the pictures first, made in memory (a small part of the file), then each picture, read from its file and written
// as base64 straight to the answer. "pictures" is the last field of the file (Export: "content" last,
// ExportContent: "pictures" last), so the pictures close the file; exportHead checks that it still is.
const (
	exportPicturesEmpty = "{}"
	exportTail          = "\n  }\n}"
	exportPictureIndent = "\n      "
	exportPicturesClose = "\n    }"
)

// exportHead is the file up to the pictures' opening brace: the file with no pictures, less "{}" and the tail.
func exportHead(f *Export) ([]byte, error) {
	c := *f
	c.ExportContent.Pictures = map[string]ExportPicture{}
	b, err := json.MarshalIndent(&c, "", "  ")
	if err != nil {
		return nil, failure(exportFailed, "writing the export's dashboards and lists", err)
	}
	end := `"pictures": ` + exportPicturesEmpty + exportTail
	if !bytes.HasSuffix(b, []byte(end)) {
		return nil, failure(exportFailed, "the export's pictures aren't the last thing in its file", nil)
	}
	return b[:len(b)-len(exportPicturesEmpty+exportTail)], nil
}

// writeExportFile writes f to w; shape writes each picture as "" (the file's entries and depth, without its
// pictures' bytes).
func writeExportFile(w io.Writer, f *Export, shape bool) error {
	head, err := exportHead(f)
	if err != nil {
		return err
	}
	stopped := func(err error) error { return failure(exportStopped, "writing the export", err) }
	if _, err := w.Write(head); err != nil {
		return stopped(err)
	}
	if len(f.Pictures) == 0 {
		if _, err := io.WriteString(w, exportPicturesEmpty+exportTail); err != nil {
			return stopped(err)
		}
		return nil
	}
	keys := make([]string, 0, len(f.Pictures))
	for k := range f.Pictures {
		keys = append(keys, k)
	}
	sort.Strings(keys) // as encoding/json orders a map's keys
	for i, k := range keys {
		key, err := json.Marshal(k)
		if err != nil {
			return failure(exportFailed, "writing a picture's fingerprint", err)
		}
		sep := "{"
		if i > 0 {
			sep = ","
		}
		if _, err := io.WriteString(w, sep+exportPictureIndent+string(key)+": "); err != nil {
			return stopped(err)
		}
		if err := writeExportPicture(w, f.Pictures[k], shape); err != nil {
			return err
		}
	}
	if _, err := io.WriteString(w, exportPicturesClose+exportTail); err != nil {
		return stopped(err)
	}
	return nil
}

// writeExportPicture writes p as json.Marshal does (its bytes in base64, quoted; null for none), reading an
// export's picture from its file only now; shape writes "" instead.
func writeExportPicture(w io.Writer, p ExportPicture, shape bool) error {
	stopped := func(err error) error { return failure(exportStopped, "writing picture "+trunc(p.sha), err) }
	if shape {
		_, err := io.WriteString(w, `""`)
		if err != nil {
			return stopped(err)
		}
		return nil
	}
	b, err := p.load()
	if err != nil {
		return err
	}
	if b == nil {
		if _, err := io.WriteString(w, "null"); err != nil {
			return stopped(err)
		}
		return nil
	}
	if _, err := io.WriteString(w, `"`); err != nil {
		return stopped(err)
	}
	enc := base64.NewEncoder(base64.StdEncoding, w)
	if _, err := enc.Write(b); err != nil {
		return stopped(err)
	}
	if err := enc.Close(); err != nil {
		return stopped(err)
	}
	if _, err := io.WriteString(w, `"`); err != nil {
		return stopped(err)
	}
	return nil
}

// WriteExport writes the export file f to w as it goes, byte for byte what json.MarshalIndent(f, "", "  ") makes,
// holding one picture at a time in memory. An error after the first bytes (a picture's file changed or couldn't
// be read again, or w stopped taking them) leaves w with part of a file: the caller must make that a failed
// download, never a short file that passes for a whole one.
func WriteExport(w io.Writer, f *Export) error {
	return writeExportFile(w, f, false)
}

// ExportSize is how many bytes WriteExport will write for f, before a byte of it is written, and the file's shape:
// the file with each picture as "" (its entries and depth, for the import's limits check, without the pictures'
// bytes).
func ExportSize(f *Export) (int64, []byte, error) {
	var b bytes.Buffer
	if err := writeExportFile(&b, f, true); err != nil {
		return 0, nil, err
	}
	size := int64(b.Len())
	for _, p := range f.Pictures {
		size += p.writtenSize() - 2
	}
	return size, b.Bytes(), nil
}

// UnmarshalJSON decodes the base64 where it is in the file. A value that isn't a string is a damaged file (an
// error, as a decode of the old text field gave); base64 that doesn't read is kept for the picture's user to refuse.
func (p *ExportPicture) UnmarshalJSON(data []byte) error {
	*p = ExportPicture{}
	if len(data) >= 2 && data[0] == '"' && data[len(data)-1] == '"' && bytes.IndexByte(data, '\\') < 0 {
		enc := data[1 : len(data)-1]
		b := make([]byte, base64.StdEncoding.DecodedLen(len(enc)))
		n, err := base64.StdEncoding.Decode(b, enc)
		p.bytes, p.notBase64 = b[:n], err
		return nil
	}
	// Escapes (another program's JSON may write "\/"), or not a string at all: read it as text first.
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	p.bytes, p.notBase64 = base64.StdEncoding.DecodeString(s)
	return nil
}

// readExport is the file b as an export of this version, or why not (plain words).
func readExport(b []byte) (*Export, error) {
	var head struct {
		Format  string `json:"format"`
		Version *int   `json:"version"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return nil, importRefused(importNotHOPS, "not JSON: "+err.Error())
	}
	if head.Format != ExportFormat || head.Version == nil || *head.Version < 1 {
		return nil, importRefused(importNotHOPS, fmt.Sprintf("format %q", trunc(head.Format)))
	}
	if *head.Version > ExportVersion {
		return nil, importRefused(importNewer, fmt.Sprintf("version %d", *head.Version))
	}
	// Read where it is: a decoder copies the whole file into a buffer of its own first (Task 5.A5b, pen test C3).
	var file Export
	if err := json.Unmarshal(b, &file); err != nil {
		return nil, importRefused(damagedDashboardWords(b), "reading the file: "+err.Error())
	}
	if len(file.Dashboards) == 0 {
		return nil, importRefused(importEmpty, "no dashboards")
	}
	for _, d := range file.Dashboards {
		if d == nil || slices.ContainsFunc(d.Tabs, func(t *Tab) bool { return t == nil || holdsEmpty(t.Items) }) {
			return nil, importRefused(importDamaged, "an empty dashboard, tab or item")
		}
		if err := importDescriptionsFit(d); err != nil {
			return nil, err
		}
		if err := importAddressFits(d.Name, d.Path); err != nil {
			return nil, err
		}
	}
	for _, l := range [][]ExportEntry{file.Icons, file.Backgrounds} {
		for i := range l {
			if err := builtInFits(&l[i]); err != nil {
				return nil, err
			}
		}
	}
	return &file, nil
}

// holdsEmpty is whether one of items, at any depth, is empty (null in the file, which HOPS never writes).
func holdsEmpty(items []*Item) bool {
	return slices.ContainsFunc(items, func(it *Item) bool { return it == nil || it.Folder != nil && holdsEmpty(it.Folder.Items) })
}

// builtInFits gives a built-in's name from the file a save's checks (EditEntry's CleanName), cleaned as a save keeps
// it. HOPS never writes one that fails them, so one that does is a damaged file, never a failure to save. Its colour
// isn't kept, so it isn't checked.
func builtInFits(e *ExportEntry) error {
	if _, mine := parseYours(e.Ref); mine {
		return nil // through the door, which gives it an upload's name rule
	}
	if e.Name != "" {
		n, err := CleanName(e.Name)
		if err != nil {
			return importRefused(importDamaged, "the built-in "+trunc(e.Ref)+"'s name: "+err.Error())
		}
		e.Name = n
	}
	return nil
}

// damagedDashboardWords is the refusal of the export file b that couldn't be read whole: when one dashboard of it
// can't be read (a setting HOPS never writes, such as a tile half a step across), it is named and the reader is sent
// to Settings › Logs for where in it (the refusal's detail, which the import logs); else the file is damaged.
func damagedDashboardWords(b []byte) string {
	var loose struct {
		Content struct {
			Dashboards []json.RawMessage `json:"dashboards"`
		} `json:"content"`
	}
	if json.Unmarshal(b, &loose) != nil {
		return importDamaged
	}
	for _, raw := range loose.Content.Dashboards {
		var d Dashboard
		if json.Unmarshal(raw, &d) == nil {
			continue
		}
		var named struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(raw, &named) // a name that isn't text reads as Untitled
		return "not imported: the dashboard " + quotedText(nameOr(named.Name)) + " is damaged in this file: it has " +
			"settings HOPS can't use, which HOPS itself never writes, so the file may have been changed by hand. Export " +
			"the dashboard again from the HOPS it came from and import the new file. " + plainerr.LogsHaveReason +
			". Nothing was imported"
	}
	return importDamaged
}

// namesTooLong lists each name of d (its own, and its tabs') longer than a save allows (MaxDashboardNameRunes), kept
// whole as an older file's is (the conversion's nameFits, ChangeNameTooLong): a dashboard upgraded with such a name
// keeps it, and its export carries it (phase 3.9 b14). A save of the dashboard then asks for a shorter one.
func namesTooLong(d *Dashboard) []Change {
	var out []Change
	if utf8.RuneCountInString(d.Name) > MaxDashboardNameRunes {
		out = append(out, Change{Kind: ChangeNameTooLong, Field: "name", Place: Place{Kind: PlaceDashboard, Dashboard: d.Name}})
	}
	for _, t := range d.Tabs {
		if utf8.RuneCountInString(t.Name) > MaxDashboardNameRunes {
			out = append(out, Change{Kind: ChangeNameTooLong, Field: "name",
				Place: Place{Kind: PlaceTab, Dashboard: d.Name, Tab: t.Name}})
		}
	}
	return out
}

// MaxDescriptionRunes is the longest description a tile or folder may have, in characters (a save's limit, api
// maxDescriptionRunes; a note's text has the same, converters.MaxNoteRunes).
const MaxDescriptionRunes = 2000

// importDescriptionsFit refuses a dashboard of the file holding a tile or folder whose description is longer than a
// save allows (MaxDescriptionRunes) (phase 3.9 b12v: the old import refused it too).
func importDescriptionsFit(d *Dashboard) error {
	var err error
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		if err != nil || utf8.RuneCountInString(it.Description) <= MaxDescriptionRunes {
			return
		}
		kind := "tile"
		if it.Kind == KindFolder {
			kind = "folder"
		}
		err = importRefused(importRefusedStart+"the "+kind+" "+quotedText(it.Name)+" on the dashboard "+quotedText(d.Name)+
			" has a description longer than "+counted.Text(MaxDescriptionRunes)+" characters. Shorten it in the HOPS it "+
			"came from, export the dashboard again, then import that file", "description too long")
	})
	return err
}

// importer is one import, inside its transaction.
type importer struct {
	ctx  context.Context
	q    querier
	add  *Adder
	file *Export
	now  int64
	out  *Imported
	opts ImportOptions
	// outside: the copies of the older file's pictures at other websites (nil: none made); offered: those the
	// conversion took, by "<list>\x00<address>"; made: the file's ids → the ids the import gave them.
	outside *OutsideCopies
	offered map[string]*outsideCopy
	made    map[string]madeID
	// asked: the older file's picture addresses the conversion asked for (the ones something imported uses).
	asked map[string]bool
	// icons and backgrounds: the file's pointer → the pointer here ("" = left out: its picture wasn't in the file).
	icons, backgrounds map[string]string
	missing            map[string]*ImportMissing // "icons\x00yours:3" → its line
	// The categories made here, and the file's icon pointer for each, set once the icons are in.
	madeCats []madeCat
	// matcher: the icon library, read at the start when Auto-match icons is asked for (nil: not matching); keptPlain:
	// the tiles it leaves as they are (import_icons.go).
	matcher   *IconMatcher
	keptPlain map[*Item]bool
	// inFile: for an older file, each converted dashboard's place in the file (nil: the dashboards are in its order).
	inFile []int
}

type madeCat struct {
	table string
	id    int64
	name  string
	icon  string // the file's pointer
}

// fileList is one of the file's two lists, with its categories.
type fileList struct {
	list    pictureList
	entries []ExportEntry
	cats    []ExportCategory
	out     *ImportedNames
	catsOut *ImportedNames
	refs    map[string]string
}

func (im *importer) run() error {
	keep, err := im.chosen(len(im.file.Dashboards))
	if err != nil {
		return err
	}
	im.onlyChosen(keep)
	if len(im.file.Dashboards) == 0 {
		return nil // every dashboard skipped: nothing to bring in
	}
	im.icons, im.backgrounds, im.missing = map[string]string{}, map[string]string{}, map[string]*ImportMissing{}
	lists := []*fileList{
		{list: iconList, entries: im.file.Icons, cats: im.file.IconCategories, out: &im.out.Icons,
			catsOut: &im.out.IconCategories, refs: im.icons},
		{list: backgroundList, entries: im.file.Backgrounds, cats: im.file.BackgroundCategories, out: &im.out.Backgrounds,
			catsOut: &im.out.BackgroundCategories, refs: im.backgrounds},
	}
	for _, l := range lists {
		if err := im.entries(l); err != nil {
			return err
		}
	}
	for _, c := range im.madeCats {
		if err := im.categoryIcon(c); err != nil {
			return err
		}
	}
	return im.dashboards()
}

// newEntry is an entry of yours the import adds, once its category is known.
type newEntry struct {
	e     ExportEntry
	bytes []byte
}

// builtInChange is a built-in whose changes from the file are given to it here.
type builtInChange struct {
	e  ExportEntry
	id int64
}

// entries brings in list l's entries: those of yours through the door, the built-ins by key.
func (im *importer) entries(l *fileList) error {
	var adds []newEntry
	var changes []builtInChange
	needCats := map[string]bool{}
	for _, e := range l.entries {
		if _, done := l.refs[e.Ref]; done {
			return importRefused(importDamaged, "the entry "+trunc(e.Ref)+" is listed twice")
		}
		if _, mine := parseYours(e.Ref); mine {
			b, err := filePictureBytes(im.file, e)
			if err != nil {
				return err
			}
			// The same picture already here is that entry (with or without its bytes in the file).
			var id int64
			var name string
			err = im.q.QueryRowContext(im.ctx, `SELECT id, name FROM `+l.list.table+` WHERE picture_sha256 = ?`, e.Picture).Scan(&id, &name)
			switch {
			case err == nil:
				l.refs[e.Ref] = YoursRef(id)
				l.out.Reused = append(l.out.Reused, name)
				continue
			case !errors.Is(err, sql.ErrNoRows):
				return failure(importFailed, "looking for the same picture in "+l.list.table, err)
			}
			if b == nil {
				l.refs[e.Ref] = ""
				im.missing[l.list.table+"\x00"+e.Ref] = &ImportMissing{List: l.list.table, Name: e.Name}
				continue
			}
			// Exactly an upload's checks (upload_checks.go): one an upload refuses is left out, as a missing one is,
			// and listed with the upload's reason.
			if b, err = asUploaded(l.list.table, e.MediaType, b); err != nil {
				l.refs[e.Ref] = ""
				im.missing[l.list.table+"\x00"+e.Ref] = &ImportMissing{List: l.list.table, Name: e.Name, Refusal: err.Error()}
				continue
			}
			adds = append(adds, newEntry{e: e, bytes: b})
			needCats[e.Category] = true
			continue
		}
		ch, known, err := im.builtIn(l, e)
		if err != nil {
			return err
		}
		if !known {
			// A built-in this HOPS doesn't have (a newer HOPS's): left out as a missing picture is, never the whole
			// import refused; what used it shows the plain icon (or loses that background), and the result names it.
			l.refs[e.Ref] = ""
			im.missing[l.list.table+"\x00"+e.Ref] = &ImportMissing{List: l.list.table, Name: e.nameInFile(), Key: e.Ref}
			continue
		}
		l.refs[e.Ref] = e.Ref
		if ch != nil {
			changes = append(changes, *ch)
			if e.Category != "" {
				needCats[e.Category] = true
			}
		}
	}
	cats, err := im.categories(l, needCats)
	if err != nil {
		return err
	}
	unknown := map[string]*ImportUnknownCategory{} // a category this HOPS doesn't have → its line
	var unknownOrder []string
	without := func(ref string) bool {
		if ref == "" || cats[ref] != "" {
			return false
		}
		u, ok := unknown[ref]
		if !ok {
			u = &ImportUnknownCategory{List: l.list.table, Name: ref, Key: ref}
			for _, c := range l.cats {
				if c.Ref == ref && strings.TrimSpace(c.Name) != "" {
					u.Name = c.Name
				}
			}
			unknown[ref], unknownOrder = u, append(unknownOrder, ref)
		}
		u.Entries++
		return true
	}
	defer func() {
		for _, ref := range unknownOrder {
			im.out.UnknownCategories = append(im.out.UnknownCategories, *unknown[ref])
		}
	}()
	var to []string // the categories the pictures added went to
	for _, a := range adds {
		var added *Added
		without(a.e.Category) // in a category this HOPS doesn't have: in Uploads (the door's rule for none)
		in := NewPicture{Bytes: a.bytes, Name: a.e.Name, Category: cats[a.e.Category], AddedBy: AddedByUpload}
		if l.list.table == "backgrounds" {
			added, err = im.add.Background(in)
		} else {
			added, err = im.add.Icon(in)
		}
		if err != nil {
			return err
		}
		l.refs[a.e.Ref] = added.Ref
		if added.Reused { // as an upload keeps it, it is an icon already here
			l.out.Reused = append(l.out.Reused, added.Name)
			continue
		}
		l.out.Added = append(l.out.Added, added.Name)
		c := cats[a.e.Category]
		if c == "" {
			c = l.list.uploads
		}
		if !slices.Contains(to, c) {
			to = append(to, c)
		}
	}
	if len(to) > 0 && !slices.Equal(to, []string{l.list.uploads}) {
		for _, c := range to {
			name, ok := CategoryNameOf(im.ctx, im.q, l.list.categories, c)
			if !ok {
				return failure(importFailed, "reading the name of the category "+trunc(c), nil)
			}
			l.out.AddedTo = append(l.out.AddedTo, name)
		}
	}
	for _, c := range changes {
		var cat any
		if c.e.Category != "" && !without(c.e.Category) {
			id, _ := parseYours(cats[c.e.Category])
			if id == 0 {
				var ok bool
				if id, ok, err = resolveCategory(im.ctx, im.q, l.list.categories, c.e.Category); err != nil || !ok {
					return failure(importFailed, "finding the category "+trunc(c.e.Category), err)
				}
			}
			cat = id
		}
		if _, err := im.q.ExecContext(im.ctx, `UPDATE `+l.list.table+` SET name = ?, category_id = ? WHERE id = ?`,
			nullText(c.e.Name), cat, c.id); err != nil {
			return failure(importFailed, "changing the built-in "+trunc(c.e.Ref), err)
		}
	}
	return nil
}

// filePictureBytes is entry e's picture from file, nil when the file doesn't carry it; bytes that aren't its
// fingerprint are a damaged file (the import's and the preview's one rule).
func filePictureBytes(file *Export, e ExportEntry) ([]byte, error) {
	if e.Picture == "" {
		return nil, importRefused(importDamaged, "the entry "+trunc(e.Ref)+" has no picture")
	}
	pic, ok := file.Pictures[e.Picture]
	if !ok {
		return nil, nil
	}
	if pic.notBase64 != nil {
		return nil, importRefused(importDamaged, "the picture of "+trunc(e.Ref)+" isn't base64: "+pic.notBase64.Error())
	}
	b := pic.bytes
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != e.Picture {
		return nil, importRefused(importDamaged, "the picture of "+trunc(e.Ref)+" isn't its fingerprint "+trunc(e.Picture))
	}
	return b, nil
}

// builtIn is whether the built-in e is one this HOPS has (known), and the change to give it (nil: none, or the
// admin's kept).
func (im *importer) builtIn(l *fileList, e ExportEntry) (*builtInChange, bool, error) {
	known, err := builtInHere(l.list, e.Ref)
	if err != nil || !known {
		return nil, false, err
	}
	ch, err := im.builtInChange(l, e)
	return ch, true, err
}

// builtInHere is whether this HOPS has the built-in ref of list.
func builtInHere(list pictureList, ref string) (bool, error) {
	if list.table != "icons" {
		_, known := BuiltInBackground(ref)
		return known, nil
	}
	_, known, err := BuiltInIcon(ref)
	if err != nil {
		return false, failure(importFailed, "reading the built-in icons", err)
	}
	return known, nil
}

// nameInFile is what to call the entry e of a file: its name there, else a built-in's key without its set
// ("mdi:server" is "server"), as an export names a built-in only when the admin did; "" for a reference changed by hand
// into neither.
func (e ExportEntry) nameInFile() string {
	if _, name, _ := strings.Cut(e.Ref, ":"); e.Name == "" && isIconKey(e.Ref) {
		return name
	}
	return e.Name
}

// builtInChange is the change to give the built-in e here (nil: none, or the admin's kept).
func (im *importer) builtInChange(l *fileList, e ExportEntry) (*builtInChange, error) {
	if e.Name == "" && e.Category == "" {
		return nil, nil // HOPS's own in the file: nothing to give it
	}
	var id int64
	var name sql.NullString
	var cat sql.NullInt64
	err := im.q.QueryRowContext(im.ctx, `SELECT id, name, category_id FROM `+l.list.table+` WHERE builtin_key = ?`, e.Ref).
		Scan(&id, &name, &cat)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return nil, failure(importFailed, "reading the built-in "+trunc(e.Ref), err)
	case name.Valid || cat.Valid:
		// The admin changed it here: theirs stays. Said only when it differs from the file's.
		if same, err := im.sameAsHere(l, e, name, cat); err != nil {
			return nil, err
		} else if !same {
			shown := name.String
			if shown == "" {
				shown = e.Ref
			}
			im.out.KeptHere = append(im.out.KeptHere, ImportKept{List: l.list.table, Ref: e.Ref, Name: shown})
		}
		return nil, nil
	}
	if id, _, err = resolvePicture(im.ctx, im.q, im.now, l.list.table, e.Ref); err != nil {
		return nil, failure(importFailed, "adding the built-in "+trunc(e.Ref), err)
	}
	return &builtInChange{e: e, id: id}, nil
}

// sameAsHere: the built-in's changes here are the file's (its category of yours compared by name).
func (im *importer) sameAsHere(l *fileList, e ExportEntry, name sql.NullString, cat sql.NullInt64) (bool, error) {
	if name.String != e.Name {
		return false, nil
	}
	if !cat.Valid || e.Category == "" {
		return cat.Valid == (e.Category != ""), nil
	}
	var key, catName sql.NullString
	if err := im.q.QueryRowContext(im.ctx, `SELECT builtin_key, name FROM `+l.list.categories+` WHERE id = ?`, cat.Int64).
		Scan(&key, &catName); err != nil {
		return false, failure(importFailed, "reading a category", err)
	}
	if key.Valid {
		return key.String == e.Category, nil
	}
	for _, c := range l.cats {
		if c.Ref == e.Category {
			return strings.EqualFold(c.Name, catName.String), nil
		}
	}
	return false, nil
}

// categories is, for each file category pointer in need, the pointer here: a built-in's key as it is; one of yours,
// the category of yours here with the same name, else a new one (in the file's order).
func (im *importer) categories(l *fileList, need map[string]bool) (map[string]string, error) {
	out := map[string]string{}
	var mine []ExportCategory
	listed := map[string]bool{}
	for _, c := range l.cats {
		listed[c.Ref] = true
		if !need[c.Ref] {
			continue
		}
		if _, yours := parseYours(c.Ref); yours {
			mine = append(mine, c)
			continue
		}
		if _, ok := BuiltInCategory(l.list.categories, c.Ref); !ok {
			out[c.Ref] = "" // a category this HOPS doesn't have (a newer HOPS's): its entries come in without it
			continue
		}
		out[c.Ref] = c.Ref
	}
	for ref := range need {
		if ref == "" {
			continue // a new entry with no category goes to Uploads (the door's rule)
		}
		if !listed[ref] {
			if _, yours := parseYours(ref); yours {
				return nil, importRefused(importDamaged, "the category "+trunc(ref)+" isn't in the file")
			}
			if _, ok := BuiltInCategory(l.list.categories, ref); !ok {
				out[ref] = "" // as above
				continue
			}
			out[ref] = ref
		}
	}
	for _, c := range mine {
		var id int64
		var name string
		err := im.q.QueryRowContext(im.ctx, `SELECT id, name FROM `+l.list.categories+` WHERE builtin_key IS NULL AND lower(name) = lower(?)`,
			strings.TrimSpace(c.Name)).Scan(&id, &name)
		switch {
		case err == nil:
			out[c.Ref] = YoursRef(id)
			l.catsOut.Reused = append(l.catsOut.Reused, name)
			continue
		case !errors.Is(err, sql.ErrNoRows):
			return nil, failure(importFailed, "looking for the category "+trunc(c.Name), err)
		}
		name, err = cleanNameOr(c.Name, func(_, detail string) *Refused { return importRefused(importDamaged, "a category's name: "+detail) })
		if err != nil {
			return nil, err
		}
		if err := nameFree(im.ctx, im.q, l.list.categories, name, 0); err != nil {
			return nil, err
		}
		var n int
		if err := im.q.QueryRowContext(im.ctx, `SELECT count(*) FROM `+l.list.categories+` WHERE builtin_key IS NULL`).Scan(&n); err != nil {
			return nil, failure(importFailed, "counting the categories of "+l.list.categories, err)
		}
		if n >= MaxCategories {
			return nil, importRefused(importRefusedStart+categoryFull(MaxCategories), fmt.Sprintf("%d of %d", n, MaxCategories))
		}
		r, err := im.q.ExecContext(im.ctx, `INSERT INTO `+l.list.categories+` (name, position)
VALUES (?, (SELECT coalesce(max(position), -1) + 1 FROM `+l.list.categories+`))`, name)
		if err != nil {
			return nil, failure(importFailed, "adding the category to "+l.list.categories, err)
		}
		if id, err = r.LastInsertId(); err != nil {
			return nil, failure(importFailed, "reading the new category's number", err)
		}
		out[c.Ref] = YoursRef(id)
		l.catsOut.Added = append(l.catsOut.Added, name)
		im.madeCats = append(im.madeCats, madeCat{table: l.list.categories, id: id, name: name, icon: c.Icon})
	}
	return out, nil
}

// categoryIcon gives a category the import made its icon from the file, once the icons are in.
func (im *importer) categoryIcon(c madeCat) error {
	icon := c.icon
	_, yours := parseYours(icon)
	if here, ok := im.icons[icon]; yours || (ok && here == "") {
		if !ok {
			return importRefused(importDamaged, "a category's icon "+trunc(icon)+" isn't in the file")
		}
		if here == "" {
			im.missing["icons\x00"+icon].Uses++
		}
		icon = here
	}
	choice, id, err := categoryIcon(im.ctx, im.q, icon)
	if err != nil {
		var r *Refused
		if errors.As(err, &r) {
			// A built-in icon this HOPS doesn't have (a newer HOPS's): the category comes in without an icon, and the
			// result names it; never the whole import refused.
			list := "icons"
			if c.table == BackgroundCategories {
				list = "backgrounds"
			}
			im.out.CategoriesWithoutIcon = append(im.out.CategoriesWithoutIcon, ImportCategoryNoIcon{List: list, Name: c.name, Icon: icon})
			return nil
		}
		return err
	}
	if _, err := im.q.ExecContext(im.ctx, `UPDATE `+c.table+` SET icon_choice = ?, icon_id = ? WHERE id = ?`, choice, id, c.id); err != nil {
		return failure(importFailed, "giving a category its icon", err)
	}
	return nil
}

// dashboards adds the file's dashboards, after those here.
func (im *importer) dashboards() error {
	if err := im.place(im.file.Dashboards, true); err != nil {
		return err
	}
	// The left-out pictures, backgrounds then icons, in the file's order.
	for _, l := range []struct {
		table   string
		entries []ExportEntry
	}{{"backgrounds", im.file.Backgrounds}, {"icons", im.file.Icons}} {
		for _, e := range l.entries {
			if m, ok := im.missing[l.table+"\x00"+e.Ref]; ok {
				im.out.Missing = append(im.out.Missing, *m)
			}
		}
	}
	return nil
}

// place saves ds as the choices say (plan): a new dashboard after those here, by the clash rule, at revision 1; a
// replaced one keeping its id, address and place, its revision raised by one. Every one gets fresh ids for its tabs,
// folders and tiles. fromFile: their picture pointers are the file's, turned into this HOPS's (pointHere); else they
// already point here (converted).
func (im *importer) place(ds []*Dashboard, fromFile bool) error {
	index, err := readIndex(im.ctx, im.q)
	if err != nil {
		return err
	}
	plan, err := im.plan(index, ds)
	if err != nil {
		return err
	}
	for i, d := range ds {
		p := plan[i]
		usual, usualPath := d.Name, d.Path
		if fromFile {
			// Before the count: a tile left out isn't brought in. An older file's were left out as it was converted
			// (runOld), before its lines were made. A remote script tile whose computer isn't paired here is left out and
			// listed by the one rule an older file's gets (dropUnpairedScripts; owner rule F6, Task 3.12 b9c).
			gone, err := dropUnpairedScripts(im.ctx, im.q, d)
			if err != nil {
				return err
			}
			im.out.Changes = append(im.out.Changes, gone...)
			leaveOutRefusedAddresses(d, &im.out.Addresses)
			// A name longer than a save allows is kept whole and listed, as an older file's is (b14).
			im.out.Changes = append(im.out.Changes, namesTooLong(d)...)
			// A folder below its minimum is made big enough and listed, as an older file's is (b12q).
			im.out.Changes = append(im.out.Changes, growUndersizedFolders(d, func(t *Tab, f *Item) Place {
				return Place{Kind: KindFolder, Name: f.Name, Dashboard: d.Name, Tab: t.Name}
			})...)
		}
		im.out.Counts.Add(d)
		fileIDs := idsOf(d)
		if err := im.freshIDs(d); err != nil {
			return err
		}
		if fromFile {
			im.keepIconsNotPlainInFile(d)
			if err := im.pointHere(d); err != nil {
				return err
			}
		}
		im.match(d)
		var base int64
		did := ImportAdd
		if p.do == ImportKeepBoth {
			did = ImportKeepBoth
		}
		if t := p.target; t != nil {
			// Replace: the dashboard here keeps its id, address and place; the save raises its revision.
			d.ID, d.Path, d.Position, base, did = t.ID, t.Path, t.Position, t.Revision, ImportReplace
		} else {
			d.Name, d.Path, d.Position = p.name, p.path, 0 // a new one goes last (the save's rule)
		}
		d.Revision = 0
		boxes := TabFolderBoxes(d)
		// The file's dashboards were stored so: a folder kept below a minimum wider than the tab (the others were
		// made big enough, above) and a link tile kept with no address stay so, as in the HOPS they came from (as a
		// duplicate). Every address is checked as a new one is:
		// the file's addresses are never trusted as stored (b12j, R17).
		keep := keptChoices{links: map[string]Link{}}
		keepNoAddress(d, keep)
		s := &saver{ctx: im.ctx, q: im.q, d: d, now: im.now, icons: map[string]int64{}, backgrounds: map[string]int64{},
			copyKept: boxes, keep: keep}
		if err := s.run(base); err != nil {
			return err
		}
		im.noteMade(fileIDs, d)
		row := DashboardImported{ID: d.ID, Name: d.Name, Path: d.Path, Usual: usual, UsualPath: usualPath, Tabs: len(d.Tabs),
			Did: did, ImportTaken: p.why}
		if p.target != nil {
			row.Replaced = p.target.Name
		}
		d.Walk(func(_ *Tab, _ []*Item, it *Item) {
			if it.Kind == KindFolder {
				row.Folders++
			} else {
				row.Tiles++
			}
		})
		im.out.Dashboards = append(im.out.Dashboards, row)
	}
	im.nameAsHere()
	return nil
}

// nameAsHere makes the result's lines name each dashboard as it is called here now (a Keep both copy, or one the clash
// rule renamed, by its new name; phase 3.9 b12o), never by the file's name, which may be another dashboard's here. A
// name the file gave two dashboards that are now called differently is left as the file has it.
func (im *importer) nameAsHere() {
	now := map[string]string{}
	for _, d := range im.out.Dashboards {
		if n, seen := now[d.Usual]; seen && n != d.Name {
			now[d.Usual] = d.Usual // two of that name, called differently now: can't tell them apart
			continue
		}
		now[d.Usual] = d.Name
	}
	rename := func(name *string) {
		if n, ok := now[*name]; ok {
			*name = n
		}
	}
	for i := range im.out.Changes {
		p := &im.out.Changes[i].Place
		if p.Kind == PlaceDashboard && p.Name == p.Dashboard {
			rename(&p.Name)
		}
		rename(&p.Dashboard)
	}
	for i := range im.out.FilePictures {
		for j := range im.out.FilePictures[i].Uses {
			rename(&im.out.FilePictures[i].Uses[j].Place.Dashboard)
		}
	}
	for i := range im.out.Secrets.Places {
		p := &im.out.Secrets.Places[i]
		if p.Kind == "dashboard" {
			rename(&p.Name)
		}
		rename(&p.Dashboard)
	}
	for i := range im.out.Addresses.Tiles {
		rename(&im.out.Addresses.Tiles[i].Dashboard)
	}
	for i := range im.out.Addresses.Away {
		rename(&im.out.Addresses.Away[i].Dashboard)
	}
}

// freshIDs gives the dashboard and everything on it new ids.
func (im *importer) freshIDs(d *Dashboard) error {
	var err error
	if d.ID, err = newNodeID("dashboard"); err != nil {
		return err
	}
	for _, t := range d.Tabs {
		if t.ID, err = newNodeID("tab"); err != nil {
			return err
		}
	}
	var items []*Item
	d.Walk(func(_ *Tab, _ []*Item, it *Item) { items = append(items, it) })
	for _, it := range items {
		prefix := "entry"
		if it.Kind == KindFolder {
			prefix = "folder"
		}
		if it.ID, err = newNodeID(prefix); err != nil {
			return err
		}
	}
	return nil
}

// newNodeID is NewNodeID, failing in the import's words.
func newNodeID(kind string) (string, error) {
	id, err := NewNodeID(kind)
	if err != nil {
		return "", failure(importFailed, "making a new id", err)
	}
	return id, nil
}

// NewNodeID is "<kind>-<random uuid>" (a version 4 UUID), the shape of the ids the editor makes (the frontend's
// newNodeId): the one maker of a new dashboard, tab, folder or tile id on the server (tenet 12).
func NewNodeID(kind string) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%s-%x-%x-%x-%x-%x", kind, b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// pointHere turns every picture pointer of d from the file's into this HOPS's. One whose picture wasn't in the file
// is left out (nothing chosen; the background goes) and counted for the result. A pointer that is in none of the
// file's lists and isn't a built-in this HOPS has (a picture of yours the file doesn't carry, an address such as
// javascript:) is a file HOPS didn't write: the import is refused as damaged, nothing changed (b12j).
func (im *importer) pointHere(d *Dashboard) error {
	var bad string
	icon := func(ref, kind string) string {
		lost := func() {
			m := im.missing["icons\x00"+ref]
			m.Uses++
			if showsPlainIcon(kind) {
				m.Tiles++
			}
		}
		if _, yours := parseYours(ref); !yours {
			here, ok := im.icons[ref]
			switch {
			case !ok && ref != "" && ref != "none" && !builtInIconHere(ref): // in no list and no built-in: damaged
				bad = ref
			case ok && here == "": // a built-in this HOPS doesn't have
				lost()
				return ""
			}
			return ref
		}
		here, ok := im.icons[ref]
		if !ok {
			bad = ref
			return ref
		}
		if here == "" {
			lost()
		}
		return here
	}
	picture := func(ref string) string {
		if _, yours := parseYours(ref); !yours {
			here, ok := im.backgrounds[ref]
			switch {
			case !ok && ref != "" && !builtInBackgroundHere(ref): // in no list and no built-in: damaged
				bad = ref
			case ok && here == "": // a built-in this HOPS doesn't have
				im.missing["backgrounds\x00"+ref].Uses++
				return ""
			}
			return ref
		}
		here, ok := im.backgrounds[ref]
		if !ok {
			bad = ref
			return ref
		}
		if here == "" {
			im.missing["backgrounds\x00"+ref].Uses++
		}
		return here
	}
	bg := func(b *Background) *Background {
		if b == nil {
			return nil
		}
		if b.Picture != "" {
			if b.Picture = picture(b.Picture); b.Picture == "" {
				return nil // its picture wasn't in the file: what's behind shows
			}
		}
		if len(b.Images) > 0 {
			kept := b.Images[:0]
			for _, ref := range b.Images {
				if r := picture(ref); r != "" {
					kept = append(kept, r)
				}
			}
			if b.Images = kept; len(kept) == 0 {
				return nil
			}
		}
		return b
	}
	// A tab or note whose icon was left out keeps no icon background or icon opacity, as the save asks (A04-1).
	look := func(l *Look, kind string) {
		ref := l.Icon
		if l.Icon = icon(ref, kind); l.Icon == "" && ref != "" {
			dropIconLook("", kind, l, func(_, _ string) { im.missing["icons\x00"+ref].LookLost = true })
		}
	}
	d.Background = bg(d.Background)
	for _, t := range d.Tabs {
		look(&t.Look, PlaceTab)
		t.Background = bg(t.Background)
	}
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		look(&it.Look, it.Kind)
		if it.Folder != nil {
			it.Folder.Background = bg(it.Folder.Background)
		}
	})
	if bad != "" {
		return importRefused(importDamaged, "the picture "+trunc(bad)+" isn't in the file's lists")
	}
	return nil
}

// builtInIconHere is whether ref is a built-in icon this HOPS has. When HOPS can't read its own lists it says yes: the
// save's check then says it couldn't check, which is the truth.
func builtInIconHere(ref string) bool {
	if !isIconKey(ref) {
		return false
	}
	_, ok, err := BuiltInIcon(ref)
	return ok || err != nil
}

// builtInBackgroundHere is whether ref is a built-in background this HOPS has.
func builtInBackgroundHere(ref string) bool {
	_, ok := BuiltInBackground(ref)
	return ok
}
