package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// The admin's choice for each dashboard of an import file (phase 3.9 b5), as the import has always offered them. A
// dashboard of the file is matched with the first dashboard here (in the list's order) with the same name (any case;
// outer spaces don't count). One with a match gets Replace, Keep both or Skip; one without, Add or Skip.
//   - Add: a new dashboard, with the clash rule (database.SampleTaken.Place) for an address (or a name in the file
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
	// Kind: what kind of file it is ("hops", "hops2" for HOPS 2's, "hops3" for a 3.0, 3.1 or 3.2 export).
	Kind string
	// IconMatchFailed: why the icons couldn't be read to count IconsMatched (technical; "" when they were).
	IconMatchFailed string
	// Counts: what the file's dashboards bring in, as the import counts them (ImportCounts).
	Counts ImportCounts
	// NotKept: the settings HOPS doesn't know in an older file, which the import won't keep (each the result's line,
	// worded for before the import: ImportPreviewLines); none for an export of this HOPS.
	NotKept []Change
	// Secrets: the places whose addresses lose a password or key (taken out as the file was read, before anything
	// else: import_secrets.go), on every dashboard of the file.
	Secrets ImportSecrets
	// Addresses: the tiles and away addresses the import will leave out, because a save refuses them
	// (import_addresses.go).
	Addresses ImportAddresses
	// Lacking: the file names of the pictures an older file's dashboards show that it doesn't carry (the import
	// removes each and lists where it was used), each once, in the order first met; none for an export of this HOPS.
	Lacking []string
	// BuiltInLacking: the file names of the built-in pictures an older file's dashboards use that this version of HOPS
	// doesn't include (the import removes each and lists where it was used and how to choose another), each once, in
	// the order first met.
	BuiltInLacking []string
	// TooBig: the pictures an older file carries that are over the most HOPS takes for their kind in an import (the
	// import leaves each out and lists where it was used: TooBigPreviewLines words them).
	TooBig []ImportFilePicture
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
	Name, Path string // as the file has them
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

// ImportPlaced is the name and address a dashboard is added at, and what already had its name or address.
type ImportPlaced struct {
	Name, Path string
	// TakenBy: the dashboard here with its name or address; "" when it was another dashboard in the file or Page.
	TakenBy string
	// Page: the HOPS page its own address is ("/settings"), or "".
	Page string
}

// The refusals of choices that don't fit the dashboards here. Nothing is changed in any of them.
const importCheckAgain = " Click Cancel, then on Settings › Dashboards click Import, choose the file and make your choices again"

func choicesDontFit(n int) *Refused {
	return importRefused(importRefusedStart+"the choices don't match the file, which has "+
		counted.Words(n, "dashboard", "dashboards")+"."+importCheckAgain, fmt.Sprintf("%d choices", n))
}

// ImportFilePreview reads the file b as ImportFile would and says what each of its dashboards matches here, changing
// nothing: no transaction, no picture written. An older file is read in its current form (CurrentForm, the
// conversion's first step), never converted. noFetch: the import will contact no other website (the look-only
// preview), so its pictures there are counted as removed, as the import removes them.
func ImportFilePreview(ctx context.Context, db *sql.DB, b []byte, noFetch bool) (*ImportPreview, error) {
	file, old, secrets, err := readAnyFile(b)
	if err != nil {
		return nil, err
	}
	out := &ImportPreview{Kind: "hops", Secrets: secrets}
	var current []any // an older file's dashboards in their current form
	if old != nil {
		out.Kind = "hops3"
		if old.hops2 {
			out.Kind = "hops2"
		}
		form, _, err := CurrentForm(old.doc)
		if err != nil {
			if cr, ok := err.(*ConvertRefusal); ok {
				return nil, convertImportRefused(cr)
			}
			return nil, err
		}
		list, _ := form["dashboards"].([]any)
		current = list
		originals, _ := old.doc["dashboards"].([]any)
		for i, x := range list {
			d, _ := x.(configdoc.Obj)
			name, _ := d["name"].(string)
			path, _ := d["path"].(string)
			tabs, _ := d["tabs"].([]any)
			row := ImportPreviewRow{Name: name, Path: path, Tabs: len(tabs)}
			if i < len(originals) {
				if row.Outside, err = outsideOfDashboards(old, originals[i:i+1]); err != nil {
					return nil, err
				}
			}
			out.Dashboards = append(out.Dashboards, row)
		}
		if err := previewConversion(ctx, db, out, old, noFetch); err != nil {
			var cr *ConvertRefusal
			if errors.As(err, &cr) { // the import's words, as the import refuses it; never the start-up upgrade's
				return nil, convertImportRefused(cr)
			}
			return nil, err
		}
	} else {
		for _, d := range file.Dashboards {
			out.Dashboards = append(out.Dashboards, ImportPreviewRow{Name: d.Name, Path: d.Path, Tabs: len(d.Tabs)})
			leaveOutRefusedAddresses(d, &out.Addresses) // as the import leaves them out, before the count
			out.Counts.Add(d)
		}
		if out.Refused, err = refusedEntries(ctx, db, file); err != nil {
			return nil, err
		}
	}
	previewMatches(ctx, db, out, file, current)
	index, err := readIndex(ctx, db)
	if err != nil {
		return nil, err
	}
	taken := database.NewSampleTaken()
	for _, e := range index {
		taken.AddDashboard(e.Name, e.Path)
	}
	for i := range out.Dashboards {
		row := &out.Dashboards[i]
		if m := matchHere(index, row.Name); m != nil {
			row.Match = &ImportMatch{ID: m.ID, Name: m.Name, Path: m.Path, Revision: m.Revision}
			continue
		}
		name, path, err := taken.Place(row.Name, row.Path)
		if err != nil {
			return nil, importRefused(importRefusedStart+"every name like \""+trunc(row.Name)+"\" is taken here. Rename some "+
				"of those dashboards on Settings › Dashboards, then try again", err.Error())
		}
		if name != row.Name || path != row.Path {
			row.AddsAs = &ImportPlaced{Name: name, Path: path, TakenBy: takenBy(index, row.Name, row.Path),
				Page: configdoc.HOPSPageOf(row.Path)}
		}
	}
	return out, nil
}

// previewConversion is the conversion of the older file old as the import makes it, as a dry run (ConvertAny with no
// Adder): nothing is brought in or written. It counts what the import brings in, the script tiles whose computer
// isn't paired here left out as the import leaves them out, and keeps the settings the import won't keep.
func previewConversion(ctx context.Context, db *sql.DB, out *ImportPreview, old *oldImport, noFetch bool) error {
	conv, err := ConvertAny(old.doc, nil, previewPics{file: old.pics, noFetch: noFetch})
	if err != nil {
		return err
	}
	for _, d := range conv.Dashboards {
		if _, err := dropUnpairedScripts(ctx, db, d); err != nil {
			return err
		}
	}
	// As the import leaves them out (runOld), before the count and before any line is made.
	conv.Changes, _ = leaveOutConverted(conv.Dashboards, &out.Addresses, conv.Changes)
	for _, d := range conv.Dashboards {
		if err := importDescriptionsFit(d); err != nil { // refused as the import refuses it (runOld)
			return err
		}
		out.Counts.Add(d)
	}
	out.PicturesUnreadable, out.MissingListDamaged = old.picsUnreadable, old.listDamaged
	_, pics := filePictureChanges(conv.Changes)
	for _, p := range pics {
		if p.Why == reasonTooBig {
			out.TooBig = append(out.TooBig, p)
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
	return nil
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

// takenBy is the name of the dashboard here with the name or address, "" when none (another dashboard in the file).
func takenBy(index []IndexEntry, name, path string) string {
	key := strings.ToLower(strings.TrimSpace(name))
	p := strings.ToLower("/" + strings.TrimLeft(strings.TrimSpace(path), "/"))
	for _, e := range index {
		if strings.ToLower(strings.TrimSpace(e.Name)) == key || strings.ToLower("/"+strings.TrimLeft(e.Path, "/")) == p {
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
	// Add and Keep both: whether its own name and address were taken, and the HOPS page its address is ("" for none).
	nameTaken, pathTaken bool
	page                 string
}

// plan checks the choices against the dashboards here (index, read in the import's transaction) and says what each
// dashboard of the file (names, in order) becomes. nil choices: every one Added.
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
	out := make([]planned, len(ds))
	taken := database.NewSampleTaken()
	for _, e := range index {
		taken.AddDashboard(e.Name, e.Path)
	}
	replacing := map[string]string{}
	for i, d := range ds {
		c := cs[i]
		out[i].do = c.Do
		if im.opts.Choices == nil || c.Do == ImportSkip {
			continue
		}
		m := matchHere(index, d.Name)
		switch c.Do {
		case ImportAdd:
			if m != nil {
				return nil, importRefused(importRefusedStart+fmt.Sprintf("a dashboard called %q is already here. Choose "+
					"Replace, Keep both or Skip for it, then import again", m.Name), "add with a match").conflict()
			}
		case ImportReplace, ImportKeepBoth:
			if m == nil {
				return nil, importRefused(importRefusedStart+fmt.Sprintf("no dashboard here is called %q any more, so "+
					"it can't be replaced or kept beside.", d.Name)+importCheckAgain, "no match").conflict()
			}
			if m.ID != c.Target {
				return nil, importRefused(importRefusedStart+fmt.Sprintf("the dashboard called %q here isn't the one "+
					"it was when the file was checked (it was changed or replaced since).", m.Name)+importCheckAgain,
					"matched "+trunc(m.ID)+", not "+trunc(c.Target)).conflict()
			}
			if c.Do == ImportKeepBoth {
				continue
			}
			if other, dup := replacing[m.ID]; dup {
				return nil, importRefused(importRefusedStart+fmt.Sprintf("%q and %q in the file would both replace %q. "+
					"Choose Replace for one only, then import again", other, d.Name, m.Name), "a dashboard replaced twice")
			}
			replacing[m.ID] = d.Name
			if m.Revision != c.Revision {
				return nil, importRefused(importRefusedStart+fmt.Sprintf("the dashboard %q was changed since the file "+
					"was checked, so it wasn't replaced.", m.Name)+importCheckAgain,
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
			return nil, importRefused(importRefusedStart+fmt.Sprintf("%q isn't a choice HOPS knows for %q.", trunc(string(c.Do)),
				d.Name)+importCheckAgain, "choice "+trunc(string(c.Do)))
		}
	}
	// Add first, then Keep both, each in the file's order.
	for _, do := range []ImportDo{ImportAdd, ImportKeepBoth} {
		for i, d := range ds {
			if out[i].do != do {
				continue
			}
			out[i].nameTaken, out[i].pathTaken = taken.Taken(d.Name, d.Path)
			out[i].page = configdoc.HOPSPageOf(d.Path)
			name, path, err := taken.Place(d.Name, d.Path)
			if err != nil {
				return nil, importRefused(importRefusedStart+"every name like \""+trunc(d.Name)+"\" is taken here. Rename some "+
					"of those dashboards on Settings › Dashboards, then try again", err.Error())
			}
			if do == ImportKeepBoth && utf8.RuneCountInString(name) > MaxDashboardNameRunes {
				return nil, importRefused(importRefusedStart+fmt.Sprintf("Keep both would name the copy of %q %q, which "+
					"is longer than %d characters. Choose Replace or Skip for it, then import again", d.Name, name,
					MaxDashboardNameRunes), "keep both name too long")
			}
			out[i].name, out[i].path = name, path
		}
	}
	return out, nil
}

// MaxDashboardNameRunes is the longest name a dashboard may have, in characters (a save's limit, and Keep both's).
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
		if t == nil {
			continue
		}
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
// they are converted, so a skipped one's stay out). The choices are narrowed alike.
func (im *importer) oldOnlyChosen(o *oldImport) (*oldImport, error) {
	list, _ := o.doc["dashboards"].([]any)
	keep, err := im.chosen(len(list))
	if err != nil {
		return nil, err
	}
	doc := configdoc.Obj{}
	for k, v := range o.doc {
		doc[k] = v
	}
	var kept []any
	var cs []ImportChoice
	for i, x := range list {
		if !keep[i] {
			d, _ := x.(configdoc.Obj)
			name, _ := d["name"].(string)
			im.out.Skipped = append(im.out.Skipped, name)
			continue
		}
		kept = append(kept, x)
		if im.opts.Choices != nil {
			cs = append(cs, im.opts.Choices[i])
		}
	}
	if im.opts.Choices != nil {
		im.opts.Choices = cs
	}
	doc["dashboards"] = kept
	return &oldImport{doc: doc, pics: o.pics, hops2: o.hops2, picsUnreadable: o.picsUnreadable, listDamaged: o.listDamaged}, nil
}
