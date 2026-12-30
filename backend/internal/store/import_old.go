package store

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// An older file at import (phase 3.9 b4; import.go): HOPS 2's dashboards, or a "hops-export" file (or a bare
// document) of 3.0 or 3.1. One at a layout no release wrote (a 3.2 development build's) is refused as a newer HOPS's
// file is (R22; Task 3.12 b9b).
// Its dashboards go through ConvertAny, the upgrade's one-off conversion, unchanged; the pictures inside the file come
// in through the door as it converts.

// oldImport is an older file's dashboards document, the pictures it carries, and what it tells of the release it is from.
type oldImport struct {
	doc configdoc.Obj
	// names: each of doc's dashboards' names, one HOPS gives it when it has none (dashboardNames).
	names []string
	pics  filePictures
	// hops2: HOPS 2's dashboards (its lines name "your HOPS 2", as the upgrade's do).
	hops2 bool
	// picsUnreadable: the file's pictures couldn't be read at all (not an object), so none come in; listDamaged: its
	// list of the pictures the exporting HOPS couldn't include is damaged. The dashboards still come in, and the
	// reader is told (Imported, ImportPreview): never a refusal of the whole file, never silent (b12l, as the old
	// import did; review 3.6c list r11, R11-4).
	picsUnreadable, listDamaged bool
}

// The 3.x export file's own keys around its document, and the keys inside it that carried pictures, not dashboards.
const (
	oldExportFormat = "hops-export"
	oldAssetsKey    = "assets"
	oldMissingKey   = "missingAssets"
)

// readAnyFile is the file b as an export of this HOPS (file), or as an older file (old), or why neither (plain words),
// with every password and key taken out of its addresses (import_secrets.go) and where each was.
func readAnyFile(b []byte) (*Export, *oldImport, ImportSecrets, error) {
	file, old, err := readFileAsIs(b)
	if err != nil {
		return nil, nil, ImportSecrets{}, err
	}
	return file, old, stripImportSecrets(file, old), nil
}

// readFileAsIs is readAnyFile before the passwords and keys are taken out.
func readFileAsIs(b []byte) (*Export, *oldImport, error) {
	var head struct {
		Format        *string         `json:"format"`
		SchemaVersion any             `json:"schemaVersion"`
		Config        json.RawMessage `json:"config"`
		Dashboards    json.RawMessage `json:"dashboards"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return nil, nil, importRefused(importNotHOPS, "not a JSON object: "+err.Error())
	}
	switch {
	case head.Format != nil && *head.Format == ExportFormat:
		file, err := readExport(b)
		return file, nil, err
	case head.Format != nil && *head.Format == oldExportFormat:
		old, err := readOldExport(b, head.SchemaVersion)
		return nil, old, err
	case head.Format == nil && head.Dashboards != nil:
		old, err := readOldDoc(b)
		return nil, old, err
	}
	format := ""
	if head.Format != nil {
		format = *head.Format
	}
	return nil, nil, importRefused(importNotHOPS, fmt.Sprintf("format %q", trunc(format)))
}

// readOldExport is a 3.x export file: {format: hops-export, schemaVersion: 3, config: <its dashboards document>}.
func readOldExport(b []byte, schema any) (*oldImport, error) {
	if n, ok := schema.(float64); !ok || n != 3 {
		if ok && n > 3 {
			return nil, importRefused(importNewer, fmt.Sprintf("schemaVersion %v", n))
		}
		return nil, importRefused(importNotHOPS, fmt.Sprintf("hops-export schemaVersion %v", schema))
	}
	var env struct {
		Config configdoc.Obj `json:"config"`
	}
	if err := json.Unmarshal(b, &env); err != nil || env.Config == nil {
		return nil, importRefused(importDamaged, fmt.Sprintf("the export's config: %v", err))
	}
	doc := env.Config
	if _, has := doc["schemaVersion"]; !has {
		doc["schemaVersion"] = 3.0 // the envelope carries it for the document inside (as an import always read it)
	}
	return oldFromDoc(doc, false)
}

// readOldDoc is a dashboards document as HOPS stored it (HOPS 2's export, or a 3.x document with no envelope).
func readOldDoc(b []byte) (*oldImport, error) {
	var doc configdoc.Obj
	dec := json.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(&doc); err != nil {
		return nil, importRefused(importDamaged, "reading the file: "+err.Error())
	}
	return oldFromDoc(doc, !configdoc.IsV3(doc))
}

// oldFromDoc takes the pictures out of doc (they aren't dashboards: a key nobody reads would be listed as a setting
// HOPS doesn't know) and checks it has dashboards.
func oldFromDoc(doc configdoc.Obj, hops2 bool) (*oldImport, error) {
	pics, unreadable := filePictures{}, false
	if raw, has := doc[oldAssetsKey]; has && raw != nil {
		m, ok := raw.(map[string]any)
		if ok {
			pics = filePictures(m)
		} else {
			unreadable = true // every picture the dashboards use is then removed, and the result says why
		}
	}
	// The pictures the exporting HOPS couldn't include are simply not in assets: the conversion lists each as missing.
	damaged := missingListDamaged(doc[oldMissingKey])
	delete(doc, oldAssetsKey)
	delete(doc, oldMissingKey)
	// A 3.x file at a layout past the one 3.0 and 3.1 wrote is from a HOPS this one doesn't know: refused in the words a
	// newer export file gets (what to do: update this HOPS), not as a layout this HOPS doesn't know (phase 3.9 b12v, the
	// old import's words). That includes this HOPS's own layout: in an older-form file only a 3.2 development build
	// wrote it (R22: no release did; Task 3.12 b9b, as the start refuses such data).
	if n, ok := configdoc.LayoutVersionOf(doc); !hops2 && ok && n > configdoc.UpgradesFromLayoutVersion {
		return nil, importRefused(importNewer, fmt.Sprintf("layoutVersion %d", n))
	}
	list, _ := doc["dashboards"].([]any)
	if len(list) == 0 {
		return nil, importRefused(importEmpty, "no dashboards")
	}
	for _, x := range list { // the address as the file has it, before the conversion gives it its "/"
		d, _ := x.(map[string]any)
		name, _ := d["name"].(string)
		if p, ok := d["path"].(string); ok {
			if err := importAddressFits(name, p); err != nil {
				return nil, err
			}
		}
	}
	return &oldImport{doc: doc, names: dashboardNames(list), pics: pics, hops2: hops2, picsUnreadable: unreadable, listDamaged: damaged}, nil
}

// missingListDamaged: a 3.x export's list of the pictures it couldn't include (missingAssets) is there but isn't a
// list, or one of its entries names no picture.
func missingListDamaged(raw any) bool {
	if raw == nil {
		return false
	}
	list, ok := raw.([]any)
	if !ok {
		return true
	}
	for _, e := range list {
		m, _ := e.(map[string]any)
		if p, _ := m["path"].(string); strings.TrimSpace(p) == "" {
			return true
		}
	}
	return false
}

// filePictures is OldPictures over a 3.x export's pictures: the picture's address as the dashboards use it → its
// bytes in base64. Never fetches: one the file doesn't carry isn't there (the conversion removes and lists it).
type filePictures map[string]any

func (p filePictures) Picture(list, ref string) (OldPicture, bool, error) {
	entry, carried := p[strings.TrimSpace(ref)]
	if !carried {
		return OldPicture{}, false, nil
	}
	a, ok := entry.(map[string]any)
	if !ok {
		return OldPicture{Unusable: reasonUnreadable}, true, nil // carried, but not as a picture: its copy is damaged
	}
	data, _ := a["data"].(string)
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(data))
	switch {
	case err != nil:
		return OldPicture{Unusable: reasonUnreadable}, true, nil // its copy in the file is damaged
	case len(b) == 0:
		return OldPicture{Unusable: reasonEmptyFile}, true, nil
	case len(b) > maxDataPicture(list):
		// Over the most an upload of its kind may be (the Settings maximum), as the old import refused it.
		return OldPicture{Unusable: reasonTooBig}, true, nil
	}
	return OldPicture{Bytes: b}, true, nil
}

// picturesNotAsked is the file names of the pictures in pics that the conversion never asked for and that no
// dashboard of the file names (inFile: a skipped dashboard's pictures are left alone, unsaid), sorted, each once:
// nothing uses them, so they aren't brought in.
func picturesNotAsked(pics filePictures, asked, inFile map[string]bool) []string {
	var refs []string
	for ref := range pics {
		if asked[strings.TrimSpace(ref)] || inFile[strings.TrimSpace(ref)] {
			continue
		}
		refs = append(refs, ref)
	}
	return pictureFileNames(refs)
}

// pictureFileNames is the file names of refs as the import's lines say them, each once, sorted.
func pictureFileNames(refs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, ref := range refs {
		name := path.Base(strings.TrimSpace(shown(ref)))
		if name == "." || name == "/" || name == "" {
			name = "a picture with no name"
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, trunc(name))
		}
	}
	sort.Strings(out)
	return out
}

// stringsIn is every string value in v's dashboards, trimmed.
func stringsIn(doc configdoc.Obj) map[string]bool {
	out := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			out[strings.TrimSpace(x)] = true
		case map[string]any:
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	walk(doc["dashboards"])
	return out
}

// runOld converts the older file's dashboards and saves them as an export's are, keeping the conversion's lines.
func (im *importer) runOld(o *oldImport) error {
	inFile := stringsIn(o.doc) // what the file's dashboards use, the skipped ones' too
	// HOPS 2's settings, read from the whole file, so the Default view still names a dashboard the admin skipped.
	v2 := configdoc.V2GlobalsNotCarried(o.doc)
	o, kept, err := im.oldOnlyChosen(o)
	if err != nil {
		return err
	}
	if list, _ := o.doc["dashboards"].([]any); len(list) == 0 {
		return nil // every dashboard skipped: nothing to bring in
	}
	conv, err := convertForImport(o.doc, o.names, im.add, importPics{im: im, file: o.pics})
	if err != nil {
		return err
	}
	im.out.PicturesUnused = picturesNotAsked(o.pics, im.asked, inFile)
	// The tiles the import leaves out go before any line is made, so the lines name only what comes in (b12o); the
	// conversion brought in none of their pictures (leavesOutRefusedTiles).
	conv.Changes = leaveOutConverted(conv.Dashboards, &im.out.Addresses, conv.Changes)
	// A dashboard's or a tab's name longer than a save allows is kept whole and listed by the conversion
	// (ChangeNameTooLong), as the start-up upgrade keeps it: HOPS 2 had no limit (b14).
	for _, d := range conv.Dashboards { // the save's description limit, as a file of this version has it (readExport)
		if err := importDescriptionsFit(d); err != nil {
			return err
		}
	}
	left, err := leftOutTilePictures(o.doc)
	if err != nil {
		return err
	}
	if only := picturesOnlyLeftOut(o.pics, left, im.asked); len(only) > 0 {
		im.out.PicturesUnused = pictureFileNames(append(im.out.PicturesUnused, only...))
	}
	for _, a := range conv.Added { // counted in the lead, as the old import counted them
		if a.List == "backgrounds" {
			im.out.Backgrounds.Added = append(im.out.Backgrounds.Added, a.Name)
		} else {
			im.out.Icons.Added = append(im.out.Icons.Added, a.Name)
		}
	}
	im.out.V2Settings = v2
	_, changes := SplitV2Settings(conv.Changes) // the import words them itself (Imported.V2Settings)
	for _, d := range conv.Dashboards {
		gone, err := dropUnpairedScripts(im.ctx, im.q, d)
		if err != nil {
			return err
		}
		changes = append(changes, gone...)
	}
	if o.hops2 {
		// As the upgrade from HOPS 2 says them (outlineLines: HOPS 2 had no outline folders to speak of).
		changes = fromRelease(outlineLines(changes, releaseHOPS2), releaseHOPS2)
	}
	// A 3.0 or 3.1 file doesn't say which it is (both wrote schemaVersion 3, layoutVersion 2, and no release), so an
	// outline folder's text-colour line keeps its outline mark and is worded as one that may look different, naming
	// both (controller 2026-12-13; WordsFor).
	// The file's own pictures that couldn't be added are said in the import's words (import_file_pictures.go), not the
	// upgrade's; they are still recorded as removed (recordPictures, from conv.Changes).
	im.out.Changes, im.out.FilePictures = filePictureChanges(changes)
	im.out.PicturesUnreadable, im.out.MissingListDamaged = o.picsUnreadable, o.listDamaged
	if len(conv.InFile) != len(kept) || (im.opts.Choices != nil && len(conv.Dashboards) != len(im.opts.Choices)) {
		return failure(importFailed, "matching the choices to the converted dashboards",
			fmt.Errorf("%d dashboards converted for %d kept and %d choices", len(conv.Dashboards), len(kept), len(im.opts.Choices)))
	}
	// The conversion orders the dashboards by their order field, which a 3.0 or 3.1 file needn't have in its list's
	// order: each choice goes with the dashboard from its place in the file, never the one at its place in that order.
	im.inFile = make([]int, len(conv.InFile))
	var paired []ImportChoice
	for j, at := range conv.InFile {
		im.inFile[j] = kept[at]
		if im.opts.Choices != nil {
			paired = append(paired, im.opts.Choices[at])
		}
	}
	if im.opts.Choices != nil {
		im.opts.Choices = paired
	}
	if im.matcher != nil {
		im.keepIconsTheConversionChanged(conv.Dashboards, conv.Changes)
	}
	if err := im.place(conv.Dashboards, false); err != nil {
		return err
	}
	return im.recordPictures(conv.Changes)
}
