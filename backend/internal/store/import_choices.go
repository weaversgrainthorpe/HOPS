package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/sampleplace"
)

// The admin's choice for each dashboard of an import file (phase 3.9 b5), as the import has always offered them. A
// dashboard of the file is matched with the first dashboard here (in the list's order) with the same name (any case;
// outer spaces don't count). One with a match gets Replace, Keep both or Skip; one without, Add or Skip.
//   - Add: a new dashboard, with the clash rule (sampleplace.SampleTaken.Place) for an address (or a name in the file
//     twice) already used.
//   - Replace: the matched dashboard's content becomes the file's. It keeps its id, its address and its place in the
//     list, and its revision goes up by one (as a save's); it takes the file's name. Refused while it is being edited
//     (ImportOptions.BeingEdited) or when it changed since the preview (its revision).
//   - Keep both: a new dashboard beside the matched one, by the clash rule: "Home (2)" at /home-2. The names Add and
//     Replace give are taken first, so a Keep both never repeats one, whatever the file's order.
//   - Skip: left out, and the pictures only it uses stay out too.
// Every choice is checked against the tables inside the import's one transaction: any refusal or failure changes
// nothing.

// ImportDo is one choice.
type ImportDo string

const (
	ImportAdd      ImportDo = "add"
	ImportReplace  ImportDo = "replace"
	ImportKeepBoth ImportDo = "keep"
	ImportSkip     ImportDo = "skip"
)

// ImportChoice is what to do with one dashboard of the file, from the preview.
type ImportChoice struct {
	Do ImportDo
	// Target: for Replace and Keep both, the id of the dashboard here the preview matched (ImportMatch.ID).
	Target string
	// Revision: for Replace, that dashboard's revision when the preview read it (ImportMatch.Revision).
	Revision int64
	// Name: the name the preview showed for the file's dashboard this choice was made for (ImportPreviewRow.Name), so
	// a choice is never used for another dashboard; "" is not checked.
	Name string
}

// ImportOptions are an import's choices. The zero value adds every dashboard of the file (the clash rule for any
// name or address already used).
type ImportOptions struct {
	// Choices: one for each dashboard of the file, in its order; nil adds them all.
	Choices []ImportChoice
	// BeingEdited refuses a Replace of the dashboard id (named name, as stored) while it is being edited: the edit
	// lease, which the caller holds (as a save's handler checks it before the store). Its error is returned as it is
	// and nothing is changed. nil: nothing is being edited.
	BeingEdited func(id, name string) error
	// Fetch copies in an older file's pictures at other websites (import_pictures.go), the caller's guarded fetch;
	// nil: none is fetched, and each is removed and listed. FileName is the file's name, for the removed-pictures
	// record.
	Fetch    Fetch
	FileName string
	// MatchIcons: Auto-match icons is ticked: each tile that came in with the plain icon gets the icon its name
	// matches here (import_icons.go).
	MatchIcons bool
}

// ImportMatch is the dashboard here a dashboard of the file matches.
type ImportMatch struct {
	ID, Name, Path string
	Revision       int64
}

// ImportPreview is what an import of a file would do, read without changing anything.
type ImportPreview struct {
	Dashboards []ImportPreviewRow
	// Kind: what kind of file it is ("hops", "hops2" for HOPS 2's, "hops3" for a 3.0 or 3.1 export).
	Kind string
	// IconMatchFailed: why the icons couldn't be read to count IconsMatched (technical; "" when they were).
	IconMatchFailed string
	// Counts: what the file's dashboards bring in, as the import counts them (ImportCounts).
	Counts ImportCounts
	// OutsideIcons: how many of Counts' OtherIcons are at other websites, which the import tries to copy (the rows'
	// Outside are the pictures, each once, however many tiles share one).
	OutsideIcons int
	// NotKept: the settings HOPS doesn't know in an older file, which the import won't keep (each the result's line,
	// worded for before the import: ImportPreviewLines); none for an export of this HOPS.
	NotKept []Change
	// NamesTooLong: the dashboards' and tabs' names longer than a save allows, which the import keeps whole (each the
	// result's line, worded for before it, ImportPreviewLines; phase 3.9 b14).
	NamesTooLong []Change
	// ScriptsLeftOut: the remote script tiles the import leaves out because their computer isn't paired here, and those
	// whose "anyone may run it" it leaves out (dropUnpairedScripts), each the result's line worded for before the
	// import (ImportPreviewLines).
	ScriptsLeftOut []Change
	// Secrets: the places whose addresses lose a password or key (taken out as the file was read, before anything
	// else: import_secrets.go), on every dashboard of the file.
	Secrets ImportSecrets
	// Addresses: the tiles and away addresses the import will leave out, because a save refuses them
	// (import_addresses.go).
	Addresses ImportAddresses
	// Lacking: the file names of the pictures an older file's dashboards show that it doesn't carry (the import
	// removes each and lists where it was used), each once, in the order first met; for an export of this HOPS, the
	// names (nameInFile) of the pictures neither in it nor here.
	Lacking []string
	// BuiltInLacking: the file names of the built-in pictures an older file's dashboards use that this version of HOPS
	// doesn't include (the import removes each and lists where it was used and how to choose another), each once, in
	// the order first met; for an export of this HOPS, their names (nameInFile).
	BuiltInLacking []string
	// TooBig: the pictures an older file carries that are over the most HOPS takes for their kind in an import (the
	// import leaves each out and lists where it was used: TooBigPreviewLines words them).
	TooBig []ImportFilePicture
	// Damaged: the pictures an older file carries whose copy in it is damaged or empty, or that it names in a way HOPS
	// can't use (the import leaves each out and lists where it was used: DamagedPreviewLines words them).
	Damaged []ImportFilePicture
	// DataPictures: the pictures kept inside an older file's addresses (data:) that are damaged or too big, which the
	// import removes, one line each where it is used (worded for before the import: ImportPreviewLines).
	DataPictures []Change
	// Refused: the pictures of the file an upload's checks refuse (upload_checks.go; the import leaves each out and
	// lists it with the upload's reason: RefusedPreviewLines words them), each once, icons first, in the order first
	// met.
	Refused []ImportRefusedPicture
	// RefusedAddresses: the pictures at addresses HOPS never connects to (outside_refused.go), each once, in the order
	// first met: the import removes each without handing it to the fetch (RefusedAddressLines words them).
	RefusedAddresses []string
	// PicturesUnreadable, MissingListDamaged: as Imported's, from the file alone.
	PicturesUnreadable, MissingListDamaged bool
	// V2Settings: HOPS 2's settings in a HOPS 2 file that HOPS 3 doesn't have (the conversion's ChangeV2Setting), in
	// the file's order, for the preview's own lines (V2SettingWords, worded as an import's); none for other files.
	V2Settings []configdoc.V2Global
}

// ImportPreviewRow is one dashboard of the file, in the file's order.
type ImportPreviewRow struct {
	// Name, Path: as the import will have them before the clash rule: an older file's as its conversion makes them (a
	// HOPS 2 dashboard, which has no address of its own, at /<its id>).
	Name, Path string
	Tabs       int
	// Match: the dashboard here with the same name; nil when none (it gets Add or Skip).
	Match *ImportMatch
	// AddsAs: with no Match, where Add puts it when not at its own name and address (the clash rule, each dashboard
	// before it in the file added); nil when it keeps both.
	AddsAs *ImportPlaced
	// Outside: the pictures it shows from other websites that the import would try to copy in, once (none is fetched
	// for the preview, so whether each can be copied isn't known yet); empty for an export of this HOPS.
	Outside OutsideAddresses
	// IconsMatched: the tiles Auto-match icons would give an icon (import_icons.go), were it ticked.
	IconsMatched int
}

// ImportPlaced is the name and address a dashboard is added at, and why (ImportTaken).
type ImportPlaced struct {
	Name, Path string
	ImportTaken
}

// ImportTaken is why the clash rule (sampleplace.SampleTaken.Place) gave a dashboard the next free name and address: the
// rule moves both together, "<name> (2)" at "<path>-2", whichever of them was taken.
type ImportTaken struct {
	// NameTaken, PathTaken: its own name, its own address was already taken (by a dashboard here, or by another
	// dashboard of the file brought in before it).
	NameTaken, PathTaken bool
	// NameInFile, PathInFile: what was taken, only by another dashboard of the file, not by one here.
	NameInFile, PathInFile bool
	// NameTakenBy, PathTakenBy: the dashboard here with its name, with its address; "" when none.
	NameTakenBy, PathTakenBy string
	// Page: the HOPS page its own address is ("/settings"), or "".
	Page string
	// Parts: its own address had several parts ("/home/media"), which the route never opens, so it was given the same
	// address in one part ("/home-media"; Task 5.A3c, owner 2026-12-20). PathTaken and Page are then of that one part.
	Parts bool
}

// takenWhy is why name and path, placed beside taken (what is here and what the import brought in before it), would be
// moved; here is what was here before the import.
func takenWhy(taken, here *sampleplace.SampleTaken, index []IndexEntry, name, path string) ImportTaken {
	var t ImportTaken
	t.NameTaken, t.PathTaken = taken.Taken(name, path)
	nameHere, pathHere := here.Taken(name, path)
	t.NameInFile, t.PathInFile = t.NameTaken && !nameHere, t.PathTaken && !pathHere
	if m := matchHere(index, name); nameHere && m != nil {
		t.NameTakenBy = m.Name
	}
	if pathHere {
		t.PathTakenBy = pathTakenBy(index, path)
	}
	t.Page = configdoc.HOPSPageOf(path)
	return t
}

// placeImported is the name and address the clash rule gives a dashboard of a file called name at path (placeFitting),
// and why. An address of several parts, which the route never opens, is first made one part (configdoc.OnePartAddress,
// Task 5.A3c, owner 2026-12-20), and the rule places that.
func placeImported(taken, here *sampleplace.SampleTaken, index []IndexEntry, name, path string) (ImportTaken, string, string, error) {
	one := configdoc.OnePartAddress(path)
	why := takenWhy(taken, here, index, name, one)
	why.Parts = one != path
	n, p, err := placeFitting(taken, name, one)
	return why, n, p, err
}

// takenSets is the clash rule's record of the dashboards here: one the import adds to as it places them (taken), and
// one of what was here before it (here).
func takenSets(index []IndexEntry) (taken, here *sampleplace.SampleTaken) {
	taken, here = sampleplace.NewSampleTaken(), sampleplace.NewSampleTaken()
	for _, e := range index {
		taken.AddDashboard(e.Name, e.Path)
		here.AddDashboard(e.Name, e.Path)
	}
	return taken, here
}

// The refusals of choices that don't fit the dashboards here. Nothing is changed in any of them.
const importCheckAgain = " Click Cancel, then on Settings › Dashboards click Import, choose the file and make your choices again"

func choicesDontFit(n int) *Refused {
	return importRefused(importRefusedStart+"the choices don't match the file, which has "+
		counted.Words(n, "dashboard", "dashboards")+"."+importCheckAgain, fmt.Sprintf("%d choices", n))
}

// ImportFilePreview reads the file b as ImportFile would and says what each of its dashboards matches here, changing
// nothing: no transaction, no picture written. An older file's rows are its dashboards as the import converts them
// (the conversion's dry run: nothing brought in), each paired with its place in the file.
func ImportFilePreview(ctx context.Context, db *sql.DB, b []byte) (*ImportPreview, error) {
	file, old, secrets, err := readAnyFile(b)
	if err != nil {
		return nil, err
	}
	out := &ImportPreview{Kind: "hops", Secrets: secrets}
	// An older file's dashboards as the import converts them (the dry run's), in the file's order; its tiles that keep
	// what the conversion left them (Auto-match leaves them as they are).
	var converted []*Dashboard
	var keptPlain map[*Item]bool
	if old != nil {
		out.Kind = "hops3"
		if old.hops2 {
			out.Kind = "hops2"
		}
		conv, err := previewConversion(out, old)
		if err != nil {
			var cr *ConvertRefusal
			if errors.As(err, &cr) { // the import's words, as the import refuses it; never the start-up upgrade's
				return nil, convertImportRefused(cr)
			}
			return nil, err
		}
		originals, _ := old.doc["dashboards"].([]any)
		if len(conv.InFile) != len(originals) {
			return nil, failure(importFailed, "matching the converted dashboards to the file's",
				fmt.Errorf("%d dashboards converted of the file's %d", len(conv.InFile), len(originals)))
		}
		// Each row from the dashboard the import will bring in, paired by its place in the file (the conversion orders
		// them by their order field, which a 3.0 or 3.1 file needn't have in its list's order).
		converted = make([]*Dashboard, len(originals))
		for j, at := range conv.InFile {
			converted[at] = conv.Dashboards[j]
		}
		for i, d := range converted {
			row := ImportPreviewRow{Name: d.Name, Path: d.Path, Tabs: len(d.Tabs)}
			if row.Outside, err = outsideOfDashboards(old, originals[i:i+1]); err != nil {
				return nil, err
			}
			out.Dashboards = append(out.Dashboards, row)
		}
		keptPlain = keptByConversion(conv.Dashboards, conv.Changes)
	} else {
		for _, d := range file.Dashboards {
			out.Dashboards = append(out.Dashboards, ImportPreviewRow{Name: d.Name, Path: d.Path, Tabs: len(d.Tabs)})
			// As the import leaves them out (place), before the count, each named as the result names it.
			gone, err := dropUnpairedScripts(ctx, db, d)
			if err != nil {
				return nil, err
			}
			out.ScriptsLeftOut = append(out.ScriptsLeftOut, beforeTheImport(gone)...)
			leaveOutRefusedAddresses(d, &out.Addresses)
			out.Counts.Add(d)
			for _, c := range namesTooLong(d) { // kept whole by the import, as an older file's (b14)
				c.beforeImport = true
				out.NamesTooLong = append(out.NamesTooLong, c)
			}
			if err := checkAsImported(d, file); err != nil {
				return nil, err
			}
		}
		if err := leftOutEntries(ctx, db, file, out); err != nil {
			return nil, err
		}
	}
	previewMatches(ctx, db, out, file, converted, keptPlain)
	index, err := readIndex(ctx, db)
	if err != nil {
		return nil, err
	}
	taken, here := takenSets(index)
	for i := range out.Dashboards {
		row := &out.Dashboards[i]
		if m := matchHere(index, row.Name); m != nil {
			row.Match = &ImportMatch{ID: m.ID, Name: m.Name, Path: m.Path, Revision: m.Revision}
			continue
		}
		why, name, path, err := placeImported(taken, here, index, row.Name, row.Path)
		if err != nil {
			return nil, importRefused(importRefusedStart+"every name like \""+trunc(row.Name)+"\" is taken here. Rename some "+
				"of those dashboards on Settings › Dashboards, then try again", err.Error())
		}
		if name != row.Name || path != row.Path {
			row.AddsAs = &ImportPlaced{Name: name, Path: path, ImportTaken: why}
		}
	}
	return out, nil
}

// dropUnpairedScripts removes from d, a dashboard of this HOPS's own export being imported,
// each remote script tile whose computer isn't paired with this HOPS, and lists it (the import's preview counts as the
// import leaves out). Owner, 2026-11-29 (F6): "helpers are new in 3.2 so will not need conversion as no previous
// release had such a concept": a file's remote script tiles come without their computers, so one this HOPS hasn't
// paired can't be kept, and the rest of the file is imported (Task 3.12 b9c: this HOPS's own export too, never refused
// whole in a save's words). No release had them, so neither an older file nor the start-up upgrade's
// released data has any (the converter reads none). Each remote script tile kept arrives for Only people
// signed in to HOPS, and one the file let anyone run is listed (ChangeScriptSignedInOnly): a file, even this HOPS's own
// export, never makes a tile that lets signed-out viewers run a script on a computer paired here (Task 5.A5b, pen test
// B7).
func dropUnpairedScripts(ctx context.Context, q querier, d *Dashboard) ([]Change, error) {
	paired := map[string]bool{}
	var changes []Change
	var walk func(items []*Item, tab *Tab, folder string) ([]*Item, error)
	walk = func(items []*Item, tab *Tab, folder string) ([]*Item, error) {
		kept := items[:0:0]
		for _, it := range items {
			if it.Folder != nil {
				inner, err := walk(it.Folder.Items, tab, it.Name)
				if err != nil {
					return nil, err
				}
				it.Folder.Items = inner
			}
			if it.Script != nil {
				ok, seen := paired[it.Script.Computer]
				if !seen {
					var one int
					err := q.QueryRowContext(ctx, `SELECT 1 FROM helpers WHERE id = ?`, it.Script.Computer).Scan(&one)
					if err != nil && !errors.Is(err, sql.ErrNoRows) {
						return nil, failure(importFailed, "looking for the computer of the remote script tile "+trunc(it.Name), err)
					}
					ok = err == nil
					paired[it.Script.Computer] = ok
				}
				if !ok {
					changes = append(changes, Change{Kind: ChangeScriptNoComputer, ID: it.ID, Old: it.Script.Computer, New: it.Script.Action,
						Place: Place{Kind: KindScript, Name: it.Name, Dashboard: d.Name, Tab: tab.Name, Folder: folder}})
					continue
				}
				if !it.Script.SignedInOnly {
					it.Script.SignedInOnly = true
					changes = append(changes, Change{Kind: ChangeScriptSignedInOnly, ID: it.ID, New: it.Script.Action,
						Place: Place{Kind: KindScript, Name: it.Name, Dashboard: d.Name, Tab: tab.Name, Folder: folder}})
				}
			}
			kept = append(kept, it)
		}
		return kept, nil
	}
	for _, tab := range d.Tabs {
		items, err := walk(tab.Items, tab, "")
		if err != nil {
			return nil, err
		}
		tab.Items = items
	}
	return changes, nil
}

// beforeTheImport marks each of changes as a line of the import's preview (worded for what the import will do).
func beforeTheImport(changes []Change) []Change {
	for i := range changes {
		changes[i].beforeImport = true
	}
	return changes
}

// previewConversion is the conversion of the older file old as the import makes it, as a dry run (ConvertAny with no
// Adder): nothing is brought in or written. It counts what the import brings in and keeps the settings the import
// won't keep.
func previewConversion(out *ImportPreview, old *oldImport) (*Converted, error) {
	conv, err := convertForImport(old.doc, old.names, nil, previewPics{file: old.pics})
	if err != nil {
		return nil, err
	}
	// The tiles the import leaves out (runOld), before the count and before any line is made.
	conv.Changes = leaveOutConverted(conv.Dashboards, &out.Addresses, conv.Changes)
	for _, d := range conv.Dashboards { // a name longer than a save allows is kept and listed (NamesTooLong), as runOld keeps it
		if err := importDescriptionsFit(d); err != nil {
			return nil, err
		}
		out.Counts.Add(d)
		out.OutsideIcons += outsideIcons(d)
	}
	out.PicturesUnreadable, out.MissingListDamaged = old.picsUnreadable, old.listDamaged
	_, pics := filePictureChanges(conv.Changes)
	for _, p := range pics {
		switch p.Why {
		case reasonTooBig:
			out.TooBig = append(out.TooBig, p)
		case reasonUnreadable, reasonEmptyFile, reasonNotAddress:
			out.Damaged = append(out.Damaged, p)
		}
	}
	out.Refused = refusedOf(pics)
	seen, seenBuiltIn := map[string]bool{}, map[string]bool{}
	for _, c := range conv.Changes {
		switch c.Kind {
		case ChangeV2Setting:
			out.V2Settings = append(out.V2Settings, V2GlobalOf(c))
		case ChangeUnknownField:
			c.beforeImport = true
			out.NotKept = append(out.NotKept, c)
		case ChangeNameTooLong:
			c.beforeImport = true
			out.NamesTooLong = append(out.NamesTooLong, c)
		case ChangePictureUnusable:
			if _, inside := c.Old.(DataPictureMark); inside { // a picture kept inside an address (data:), by its mark
				c.beforeImport = true
				out.DataPictures = append(out.DataPictures, c)
			}
		case ChangeOutsideRemoved:
			if ref, ok := c.Old.(string); ok && c.Reason == removalRefused && !slices.Contains(out.RefusedAddresses, ref) {
				out.RefusedAddresses = append(out.RefusedAddresses, ref)
			}
		case ChangePictureMissing:
			if ref, ok := c.Old.(string); ok && !seen[ref] && !old.picsUnreadable {
				seen[ref] = true
				out.Lacking = append(out.Lacking, path.Base(ref))
			}
		case ChangeBuiltInMissing:
			if ref := c.pictureRef; ref != "" && !seenBuiltIn[ref] {
				seenBuiltIn[ref] = true
				out.BuiltInLacking = append(out.BuiltInLacking, path.Base(ref))
			}
		}
	}
	return conv, nil
}

// matchHere is the first dashboard here (in the list's order) whose name is name, any case, outer spaces not counting.
func matchHere(index []IndexEntry, name string) *IndexEntry {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return nil
	}
	for i := range index {
		if strings.ToLower(strings.TrimSpace(index[i].Name)) == key {
			return &index[i]
		}
	}
	return nil
}

// pathTakenBy is the name of the dashboard here at the address path (exactly, capitals counting, as the clash rule
// compares it), "" when none.
func pathTakenBy(index []IndexEntry, path string) string {
	p := configdoc.OneAddressForm(strings.TrimSpace(path))
	for _, e := range index {
		if configdoc.OneAddressForm(e.Path) == p {
			return e.Name
		}
	}
	return ""
}

// planned is what the import does with one dashboard of the file.
type planned struct {
	do         ImportDo
	name, path string      // Add and Keep both: where it goes
	target     *IndexEntry // Replace: the dashboard here it replaces
	// Add and Keep both: why its own name and address weren't kept.
	why ImportTaken
}

// plan checks the choices against the dashboards here (index, read in the import's transaction) and says what each
// dashboard of the file (ds, each with its choice at the same place) becomes. nil choices: every one Added. They are
// placed in the file's order (im.inFile), as the preview places them.
func (im *importer) plan(index []IndexEntry, ds []*Dashboard) ([]planned, error) {
	cs := im.opts.Choices
	if cs == nil {
		cs = make([]ImportChoice, len(ds))
		for i := range cs {
			cs[i].Do = ImportAdd
		}
	} else if len(cs) != len(ds) {
		return nil, choicesDontFit(len(ds))
	}
	for i, d := range ds { // each choice is for the dashboard the preview showed it with, never another
		if cs[i].Name != "" && !strings.EqualFold(strings.TrimSpace(cs[i].Name), strings.TrimSpace(d.Name)) {
			return nil, importRefused(importRefusedStart+"the choices don't match the file's dashboards."+importCheckAgain,
				fmt.Sprintf("choice %d is for %q, the dashboard there is %q", i, trunc(cs[i].Name), trunc(d.Name)))
		}
	}
	order := im.fileOrder(len(ds))
	out := make([]planned, len(ds))
	taken, here := takenSets(index)
	replacing := map[string]string{}
	for _, i := range order {
		d, c := ds[i], cs[i]
		out[i].do = c.Do
		if im.opts.Choices == nil || c.Do == ImportSkip {
			continue
		}
		m := matchHere(index, d.Name)
		switch c.Do {
		case ImportAdd:
			if m != nil {
				return nil, importRefused(importRefusedStart+fmt.Sprintf("a dashboard called %s is already here. Choose "+
					"Replace, Keep both or Skip for it, then import again", plainerr.Quoted(m.Name)), "add with a match").conflict()
			}
		case ImportReplace, ImportKeepBoth:
			if m == nil {
				return nil, importRefused(importRefusedStart+fmt.Sprintf("no dashboard here is called %s any more, so "+
					"it can't be replaced or kept beside.", plainerr.Quoted(d.Name))+importCheckAgain, "no match").conflict()
			}
			if m.ID != c.Target {
				return nil, importRefused(importRefusedStart+fmt.Sprintf("the dashboard called %s here isn't the one "+
					"it was when the file was checked (it was changed or replaced since).", plainerr.Quoted(m.Name))+importCheckAgain,
					"matched "+trunc(m.ID)+", not "+trunc(c.Target)).conflict()
			}
			if c.Do == ImportKeepBoth {
				continue
			}
			if other, dup := replacing[m.ID]; dup {
				return nil, importRefused(importRefusedStart+fmt.Sprintf("%s and %s in the file would both replace %s. "+
					"Choose Replace for one only, then import again", plainerr.Quoted(other), plainerr.Quoted(d.Name), plainerr.Quoted(m.Name)), "a dashboard replaced twice")
			}
			replacing[m.ID] = d.Name
			if m.Revision != c.Revision {
				return nil, importRefused(importRefusedStart+fmt.Sprintf("the dashboard %s was changed since the file "+
					"was checked, so it wasn't replaced.", plainerr.Quoted(m.Name))+importCheckAgain,
					fmt.Sprintf("checked at revision %d; the stored revision is %d", c.Revision, m.Revision)).conflict()
			}
			if im.opts.BeingEdited != nil {
				if err := im.opts.BeingEdited(m.ID, m.Name); err != nil {
					return nil, err
				}
			}
			out[i].target = m
			// Its name is the file's from now on: a Keep both never takes it.
			taken.AddDashboard(d.Name, m.Path)
		default:
			return nil, importRefused(importRefusedStart+quotedText(string(c.Do))+" isn't a choice HOPS knows for "+
				plainerr.Quoted(d.Name)+"."+importCheckAgain, "choice "+trunc(string(c.Do)))
		}
	}
	// Add first, then Keep both, each in the file's order.
	for _, do := range []ImportDo{ImportAdd, ImportKeepBoth} {
		for _, i := range order {
			d := ds[i]
			if out[i].do != do {
				continue
			}
			why, name, path, err := placeImported(taken, here, index, d.Name, d.Path)
			out[i].why = why
			if err != nil {
				return nil, importRefused(importRefusedStart+"every name like \""+trunc(d.Name)+"\" is taken here. Rename some "+
					"of those dashboards on Settings › Dashboards, then try again", err.Error())
			}
			out[i].name, out[i].path = name, path
		}
	}
	return out, nil
}

// fileOrder is the places 0..n-1 of the dashboards being placed, in the file's order (im.inFile; nil: as they are).
func (im *importer) fileOrder(n int) []int {
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	if len(im.inFile) == n {
		slices.SortStableFunc(order, func(a, b int) int { return im.inFile[a] - im.inFile[b] })
	}
	return order
}

// MaxDashboardNameRunes is the longest name a dashboard may have, in characters (a save's limit; NameFitting keeps
// the names HOPS makes within it).
const MaxDashboardNameRunes = 200

// chosen is which of the file's dashboards aren't skipped (nil choices: all), checking the choices' count.
func (im *importer) chosen(n int) ([]bool, error) {
	keep := make([]bool, n)
	cs := im.opts.Choices
	if cs != nil && len(cs) != n {
		return nil, choicesDontFit(n)
	}
	for i := range keep {
		keep[i] = cs == nil || cs[i].Do != ImportSkip
	}
	return keep, nil
}

// onlyChosen is the file with only the dashboards not skipped, and only the entries they use (with the icons of the
// categories those entries are in), so a skipped dashboard's pictures stay out, as they always did. The choices are
// narrowed alike.
func (im *importer) onlyChosen(keep []bool) {
	f := *im.file
	f.Dashboards = nil
	var cs []ImportChoice
	used := map[string]bool{}
	for i, d := range im.file.Dashboards {
		if !keep[i] {
			im.out.Skipped = append(im.out.Skipped, d.Name)
			continue
		}
		f.Dashboards = append(f.Dashboards, d)
		if im.opts.Choices != nil {
			cs = append(cs, im.opts.Choices[i])
		}
		for _, ref := range pictureRefs(d) {
			used[ref] = true
		}
	}
	if im.opts.Choices != nil {
		im.opts.Choices = cs
	}
	// The icons of the categories the kept entries are in (and theirs, in turn).
	catIcon := map[string]string{}
	for _, c := range im.file.IconCategories {
		catIcon["i\x00"+c.Ref] = c.Icon
	}
	for _, c := range im.file.BackgroundCategories {
		catIcon["b\x00"+c.Ref] = c.Icon
	}
	for grew := true; grew; {
		grew = false
		for _, l := range []struct {
			tag     string
			entries []ExportEntry
		}{{"i", im.file.Icons}, {"b", im.file.Backgrounds}} {
			for _, e := range l.entries {
				if !used[l.tag+"\x00"+e.Ref] || e.Category == "" {
					continue
				}
				if icon := catIcon[l.tag+"\x00"+e.Category]; icon != "" && !used["i\x00"+icon] {
					used["i\x00"+icon], grew = true, true
				}
			}
		}
	}
	f.Icons, f.Backgrounds = nil, nil
	for _, e := range im.file.Icons {
		if used["i\x00"+e.Ref] {
			f.Icons = append(f.Icons, e)
		}
	}
	for _, e := range im.file.Backgrounds {
		if used["b\x00"+e.Ref] {
			f.Backgrounds = append(f.Backgrounds, e)
		}
	}
	im.file = &f
}

// pictureRefs is every picture pointer of d: "i\x00<ref>" for an icon, "b\x00<ref>" for a background's picture.
func pictureRefs(d *Dashboard) []string {
	var out []string
	icon := func(ref string) {
		if ref != "" && ref != "none" {
			out = append(out, "i\x00"+ref)
		}
	}
	bg := func(b *Background) {
		if b == nil {
			return
		}
		if b.Picture != "" {
			out = append(out, "b\x00"+b.Picture)
		}
		for _, ref := range b.Images {
			out = append(out, "b\x00"+ref)
		}
	}
	bg(d.Background)
	for _, t := range d.Tabs {
		icon(t.Icon)
		bg(t.Background)
	}
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		icon(it.Icon)
		if it.Folder != nil {
			bg(it.Folder.Background)
		}
	})
	return out
}

// oldOnlyChosen is the older file's document with only the dashboards not skipped (their pictures come in only as
// they are converted, so a skipped one's stay out), and the place in the file of each kept one. The choices are
// narrowed alike, still in the file's order (runOld pairs them with the converted dashboards by those places).
func (im *importer) oldOnlyChosen(o *oldImport) (*oldImport, []int, error) {
	list, _ := o.doc["dashboards"].([]any)
	keep, err := im.chosen(len(list))
	if err != nil {
		return nil, nil, err
	}
	doc := configdoc.Obj{}
	for k, v := range o.doc {
		doc[k] = v
	}
	var kept []any
	var names []string
	var at []int
	var cs []ImportChoice
	for i, x := range list {
		if !keep[i] {
			im.out.Skipped = append(im.out.Skipped, o.names[i])
			continue
		}
		kept, names = append(kept, x), append(names, o.names[i])
		at = append(at, i)
		if im.opts.Choices != nil {
			cs = append(cs, im.opts.Choices[i])
		}
	}
	if im.opts.Choices != nil {
		im.opts.Choices = cs
	}
	doc["dashboards"] = kept
	return &oldImport{doc: doc, names: names, pics: o.pics, hops2: o.hops2, picsUnreadable: o.picsUnreadable, listDamaged: o.listDamaged}, at, nil
}

// checkAsImported refuses at the preview, in the import's words, a dashboard of this HOPS's own file that the import's
// save would refuse (a file edited by hand, or damaged), so the preview never offers what the import then refuses
// (Task 5.A6): the import's own steps before its save (place), on the preview's own copy of the file's dashboard. A
// built-in the file lists and this HOPS doesn't have (a later HOPS's) is no reason: the import leaves it out and says so.
func checkAsImported(d *Dashboard, file *Export) error {
	growUndersizedFolders(d, func(t *Tab, f *Item) Place {
		return Place{Kind: KindFolder, Name: f.Name, Dashboard: d.Name, Tab: t.Name}
	})
	if err := (&importer{}).freshIDs(d); err != nil {
		return err
	}
	keep := keptChoices{links: map[string]Link{}, pictures: map[string]bool{}}
	keepNoAddress(d, keep)
	for _, e := range slices.Concat(file.Icons, file.Backgrounds) {
		keep.pictures[e.Ref] = true
	}
	if err := checkDashboardWith(d, TabFolderBoxes(d), keep); err != nil {
		var r *Refusal
		if errors.As(err, &r) {
			return importRefusal(r)
		}
		return err
	}
	return nil
}
