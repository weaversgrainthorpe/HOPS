package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/converters"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The import: POST /api/config/import answers from the tables, through converters.Preview (preview=true: reads only, writes nothing, takes no backup) and
// converters.Import (the admin's choices, in one transaction, after the backup before a change: tablesChange). The
// answer keeps the shape the Import dialog reads (importResult.ts); its lines are worded here, from the reader's side.

// importReplyTime is how long the import's reply may take: an older file's pictures at other websites are copied in
// before the transaction (each kind given up to 30 seconds), then the dashboards are saved. The server's own reply
// limit (Settings › Global settings) is raised for this request only, so the import is never cut off part-way.
const importReplyTime = 3 * time.Minute

// importPreviewOnly: the request is the import's preview (preview=true in its address, as the page sends it), which
// changes nothing, so HOPS takes no backup before it (tablesChange).
func importPreviewOnly(req *http.Request) bool {
	return req.URL.Path == "/api/config/import" && req.URL.Query().Get("preview") == "true"
}

// importChange: the request is an import (not its preview), which changes the dashboards: HOPS backs up first.
func importChange(method, path string) bool {
	return method == http.MethodPost && path == "/api/config/import"
}

// importApps names the app a file of another app came from, for the conversion's lines (store.ImportChangeLines).
var importApps = map[string]string{"homer": "Homer", "dashy": "Dashy", "heimdall": "Heimdall", "heimdall-sqlite": "Heimdall"}

// importKindOf is the file's kind for importKinds: an export of this HOPS ("format": "hops") is "hops-own", and a
// HOPS 3 document on its own (schemaVersion 3 or later) is a 3.0 or 3.1 one; only the rest of the converters' "hops"
// files are HOPS 2's.
func importKindOf(format string, data []byte) string {
	if format == "hops" {
		var head struct {
			Format        string `json:"format"`
			SchemaVersion int    `json:"schemaVersion"`
		}
		if json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &head) == nil { // a byte order mark: as the converters read it
			switch {
			case head.Format == store.ExportFormat:
				return "hops-own"
			case head.SchemaVersion >= 3:
				return "hops-v3"
			}
		}
	}
	return format
}

// importTablesRow is one dashboard of the file in the preview's answer (importResult.ts ImportPreviewRow).
type importTablesRow struct {
	Index           int                `json:"index"`
	Name            string             `json:"name"`
	Path            string             `json:"path"`
	Tabs            int                `json:"tabs"`
	Clash           *importTablesClash `json:"clash"`
	AddsAs          string             `json:"addsAs,omitempty"`
	CopyBackgrounds int                `json:"copyBackgrounds"`
	CopyIcons       int                `json:"copyIcons"`
	IconsMatched    int                `json:"iconsMatched"`
}

type importTablesClash struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Revision int64  `json:"revision"`
}

// importOnTables is the import (or its preview) of data, the uploaded file named fileName, on the tables.
func (r *Router) importOnTables(w http.ResponseWriter, req *http.Request, data []byte, fileName string, matchIcons bool) {
	if importPreviewOnly(req) || req.FormValue("preview") == "true" {
		// In the form: a page of HOPS 3.1.0, left open while HOPS was upgraded, asks for its preview there. It
		// must never become an import; the backup made for it goes.
		markNothingChanged(req)
		r.importPreviewTables(w, req, data)
		return
	}
	opts := store.ImportOptions{FileName: fileName, MatchIcons: matchIcons}
	opts.Fetch = r.outsideFetch()
	lease := leaseTokenOf(req)
	opts.BeingEdited = func(id, name string) error {
		if le := r.editLeaseRefusal(id, configdoc.Obj{"id": id, "name": name}, lease); le != nil {
			return le
		}
		return nil
	}
	choices, ae := importTablesChoices(req)
	if ae != nil {
		writeAPIError(w, ae)
		return
	}
	opts.Choices = choices
	if len(choices) > 0 { // none for a file of dashboards doesn't fit it: the store refuses it, naming how many
		allSkipped := true
		for _, c := range choices {
			allSkipped = allSkipped && c.Do == store.ImportSkip
		}
		if allSkipped {
			markNothingChanged(req) // the backup made for it goes: nothing changed
			writeJSON(w, map[string]any{"success": true, "imported": 0, "summary": newImportSummary(),
				"message": "Nothing was imported: every dashboard was skipped."})
			return
		}
	}
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(importReplyTime)); err != nil &&
		!errors.Is(err, http.ErrNotSupported) {
		slog.Warn("import: couldn't give the reply more time", "component", "import", "error", err)
	}
	im, notes, format, err := converters.Import(req.Context(), r.storeDB, r.pictureStore(), data, opts)
	r.helperRuns.TilesChanged()
	if err != nil {
		writeAPIError(w, importTablesRefusal(err))
		return
	}
	resp := importTablesResult(im, notes, importKindOf(format, data))
	if warning := backupWarning(req); warning != "" {
		resp["warning"] = warning
	}
	writeJSON(w, resp)
}

// importTablesChoices reads the choices, targets, revisions and names fields (one each per dashboard of the file, in
// its order, from the preview); nil when the request has none (every dashboard added).
func importTablesChoices(req *http.Request) ([]store.ImportChoice, *apiError) {
	raw := req.FormValue("choices")
	if raw == "" {
		return nil, nil
	}
	const again = " Click Cancel, then on Settings › Dashboards click Import, choose the file and make your choices again."
	var cs []string
	var targets []string
	var revisions []int64
	if json.Unmarshal([]byte(raw), &cs) != nil {
		return nil, newAPIError(http.StatusBadRequest, "Not imported: HOPS couldn't read your choices. Nothing was imported."+again)
	}
	if t := req.FormValue("targets"); t != "" && json.Unmarshal([]byte(t), &targets) != nil {
		return nil, newAPIError(http.StatusBadRequest, "Not imported: HOPS couldn't read your choices. Nothing was imported."+again)
	}
	if rv := req.FormValue("revisions"); rv != "" && json.Unmarshal([]byte(rv), &revisions) != nil {
		return nil, newAPIError(http.StatusBadRequest, "Not imported: HOPS couldn't read your choices. Nothing was imported."+again)
	}
	var names []string // the name the preview showed for each, so a choice is never used for another dashboard
	if n := req.FormValue("names"); n != "" && json.Unmarshal([]byte(n), &names) != nil {
		return nil, newAPIError(http.StatusBadRequest, "Not imported: HOPS couldn't read your choices. Nothing was imported."+again)
	}
	out := make([]store.ImportChoice, len(cs))
	if len(targets) != len(cs) {
		// The preview gives each dashboard of the file its clash (or none): choices without them weren't made on
		// that page, so they fit no file. None at all: the store refuses them, saying how many the file has.
		return []store.ImportChoice{}, nil
	}
	for i, c := range cs {
		out[i].Do = store.ImportDo(c)
		out[i].Target = targets[i]
		if i < len(names) {
			out[i].Name = names[i]
		}
		if i < len(revisions) {
			out[i].Revision = revisions[i]
		}
	}
	return out, nil
}

// importTablesRefusal is an import (or preview) that couldn't be done, in plain words: nothing was changed.
func importTablesRefusal(err error) *apiError {
	var ae *apiError
	var fe *converters.FormatError
	var failure *store.Failure
	var plain interface{ Plain() string }
	var refused *store.Refused
	var unreadable *converters.UnreadableError
	switch {
	case errors.As(err, &ae):
		return ae // the edit lease's refusal, as a save's
	case errors.Is(err, converters.ErrImportTooLarge):
		if errors.As(err, &unreadable) {
			err = unreadable.Err // the limit's own words, never the reader's "reading the heimdall file"
		}
		return newAPIError(http.StatusBadRequest, tooBigRefusal(err))
	case errors.As(err, &fe):
		return newAPIError(http.StatusBadRequest, "Not imported: "+fe.Error()+" Nothing was imported.")
	case errors.As(err, &unreadable):
		slog.Warn("import: the file couldn't be read", "component", "import", "error", err)
		return newAPIError(http.StatusBadRequest, unreadableWords(unreadable))
	case errors.As(err, &failure):
		slog.Error("import: couldn't import the file", "component", "import", "detail", failure.Detail())
		return newAPIError(http.StatusInternalServerError, sentence(failure.Plain()))
	case errors.As(err, &refused) && refused.Conflict:
		// A choice that clashes with a dashboard here, or one changed since the file was checked: a conflict, as
		// every revision check and the old import answer it (tenet 12).
		slog.Info("import: the file was refused", "component", "import", "error", err)
		return newAPIError(http.StatusConflict, sentence(refused.Plain()))
	case errors.As(err, &plain):
		// The check's own words, when it has them, go to the log the refusal may point to (R17-2).
		var technical interface{ Detail() string }
		if errors.As(err, &technical) && technical.Detail() != "" {
			slog.Info("import: the file was refused", "component", "import", "error", err, "detail", technical.Detail())
		} else {
			slog.Info("import: the file was refused", "component", "import", "error", err)
		}
		return newAPIError(http.StatusBadRequest, sentence(plain.Plain()))
	}
	return plainAPIError(http.StatusInternalServerError, "Couldn't import the file, nothing was changed", err)
}

// unreadableWords says why a file of a kind Import knows couldn't be read, naming that app's file (as the old import
// said it).
func unreadableWords(e *converters.UnreadableError) string {
	switch e.Format {
	case "heimdall-sqlite":
		return "Not imported: " + heimdallDatabaseProblem(e.Err) + " Nothing was imported."
	case "hops-v3":
		return "This HOPS export can't be imported: it is damaged or incomplete. Export it again and import the new file. Nothing was imported."
	case "homer":
		return "This Homer file couldn't be read: it may be damaged, or not Homer's config.yml. Nothing was imported."
	case "dashy":
		return "This Dashy file couldn't be read: it may be damaged, or not Dashy's conf.yml. Nothing was imported."
	case "heimdall":
		return "This Heimdall file couldn't be read: it may be damaged, or not Heimdall's export file. Nothing was imported."
	}
	return "This file couldn't be read: it may be damaged. Nothing was imported."
}

// importPreviewTables answers the preview: what kind of file, its dashboards with their match here, what the
// converter couldn't carry, and the pictures the import would copy in. Nothing is written.
func (r *Router) importPreviewTables(w http.ResponseWriter, req *http.Request, data []byte) {
	p, notes, format, err := converters.Preview(req.Context(), r.storeDB, data)
	if err != nil {
		writeAPIError(w, importTablesRefusal(err))
		return
	}
	kind := importKinds[importKindOf(format, data)]
	rows := make([]importTablesRow, len(p.Dashboards))
	copyBg, copyIcons := 0, 0
	for i, d := range p.Dashboards {
		row := importTablesRow{Index: i, Name: d.Name, Path: d.Path, Tabs: d.Tabs, IconsMatched: d.IconsMatched,
			CopyBackgrounds: len(d.Outside.Backgrounds), CopyIcons: len(d.Outside.Icons)}
		if d.Match != nil {
			row.Clash = &importTablesClash{ID: d.Match.ID, Name: d.Match.Name, Path: d.Match.Path, Revision: d.Match.Revision}
		}
		if d.AddsAs != nil {
			row.AddsAs = addsAsWords(d.Name, d.Path, *d.AddsAs)
		}
		copyBg += row.CopyBackgrounds
		copyIcons += row.CopyIcons
		rows[i] = row
	}
	// HOPS 2's settings first, and those that need nothing last, as the result orders them (worded before any choice).
	v2Check, v2Nothing := v2GlobalLinesByNeed(p.V2Settings, store.V2SettingsFrom{Imported: true})
	check, nothing := splitConverterNotes(notes)
	check = append(v2Check, check...)
	check = append(check, secretLines(p.Secrets)...) // what won't be kept, in the result's words
	check = append(check, leftOutAddressLines(p.Addresses)...)
	// The file's pictures as a whole first, from the file alone (review 3.6c list r13, R13-1), as the old preview said.
	if p.PicturesUnreadable {
		check = append(check, previewAssetsUnreadable)
	}
	if p.MissingListDamaged {
		check = append(check, previewListDamaged)
	}
	check = append(check, lackingPicturesLine(p.Lacking)...)
	check = append(check, builtInLackingLine(p.BuiltInLacking)...)
	check = append(check, store.TooBigPreviewLines(p.TooBig)...)
	check = append(check, store.DamagedPreviewLines(p.Damaged)...)
	check = append(check, store.ImportPreviewLines(p.DataPictures)...)
	check = append(check, store.RefusedPreviewLines(p.Refused)...)
	check = append(check, store.RefusedAddressLines(p.RefusedAddresses, true)...)
	check = append(check, store.ImportPreviewLines(p.NamesTooLong)...)   // kept whole; a save then asks for a shorter one
	check = append(check, store.ImportPreviewLines(p.ScriptsLeftOut)...) // their computer isn't paired here
	if p.IconMatchFailed != "" {
		slog.Warn("import preview: couldn't read the icons to count Auto-match icons", "component", "import", "detail", p.IconMatchFailed)
		check = append(check, "HOPS couldn't read its own icons, so it can't say yet how many tiles Auto-match icons "+
			"gives an icon. It tries again when you click Import, and the result says how it went.")
	}
	// What the file has that can't come across, those that need something first (the dialog's one list), ending with
	// the settings HOPS doesn't know that the import won't keep (the result's lines for them, worded for before it).
	nothing = append(nothing, store.ImportPreviewLines(p.NotKept)...)
	nothing = append(nothing, v2Nothing...)
	writeJSON(w, map[string]any{
		"preview":    true,
		"kind":       kind,
		"counts":     p.Counts,
		"dashboards": rows,
		"notCarried": nonNil(append(check, nothing...)),
		"copyIn":     map[string]int{"backgrounds": copyBg, "icons": copyIcons, "tileIcons": p.OutsideIcons},
	})
}

// lackingPicturesLine is the preview's line for the pictures the file's dashboards show that it doesn't carry (review
// 3.6c list r13, R13-7's words), counted, named; none for none.
func lackingPicturesLine(names []string) []string {
	n := len(names)
	if n == 0 {
		return nil
	}
	return []string{counted.Words(n, "picture the dashboards use isn't in the file", "pictures the dashboards use aren't in the file") +
		namesAfter(names) + store.ImportListsWhere(n, "what to do")}
}

// builtInLackingLine is the preview's line for the built-in pictures the file's dashboards use that this version of
// HOPS doesn't include (review 3.6c list r13, R13-7's words), counted, named; none for none.
func builtInLackingLine(names []string) []string {
	n := len(names)
	if n == 0 {
		return nil
	}
	return []string{counted.Words(n, "built-in picture the dashboards use isn't in this version of HOPS",
		"built-in pictures the dashboards use aren't in this version of HOPS") + namesAfter(names) +
		store.ImportListsWhere(n, "how to choose another")}
}

// namesAfter is ": " and the names in quotes, those that have one ("" for none: a file changed by hand).
func namesAfter(names []string) string {
	if names = slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == "" }); len(names) == 0 {
		return ""
	}
	return ": " + joinNames(quoted(names))
}

// wasWere is one for a count of 1, else several.
func wasWere(n int, one, several string) string {
	if n == 1 {
		return one
	}
	return several
}

// importTablesResult is the import's answer (importResult.ts ImportResult): the message (what kind of file, what it
// did with each dashboard, then each group of lines counted with its heading), and the lines by what each needs from
// the reader: Check these (notCarried), You may want to look at (changes), Nothing to do (changesNothingToDo,
// notCarriedNothingToDo).
func importTablesResult(im *store.Imported, notes []converters.Note, format string) map[string]any {
	sum := newImportSummary()
	var names []string
	for _, d := range im.Dashboards {
		names = append(names, d.Name)
		switch d.Did {
		case store.ImportReplace:
			sum.Replaced = append(sum.Replaced, d.Name)
		case store.ImportKeepBoth:
			sum.keep(d.Usual, d.Name, importedAtWords(d, true))
		default:
			sum.add(d.Name, importedAtWords(d, false))
		}
	}
	sum.Skipped = append(sum.Skipped, im.Skipped...)

	// HOPS 2's settings, worded as an import's (the old import's lines; review 3.6c lists r10, r11), the Default view's
	// dashboard named as it is here now: first under Check these, with their own counts in the lead.
	v2 := im.V2Settings
	v2Check, v2Nothing := v2GlobalLinesByNeed(v2, store.V2SettingsFrom{Imported: true, DefaultView: importedDefaultView(v2, im)})
	check, nothing := splitConverterNotes(notes)
	check = append(v2Check, check...)
	check = append(check, secretLines(im.Secrets)...)
	check = append(check, leftOutAddressLines(im.Addresses)...)
	missing, unused := importMissingLines(im.Missing)
	check = append(check, missing...)
	nothing = append(nothing, unused...)
	// The file's pictures as a whole first (each by itself), then one line for each picture (review 3.6c list r12,
	// R12-3), as the old import said them.
	var filePics []string
	if im.PicturesUnreadable {
		filePics = append(filePics, assetsUnreadable)
	}
	if im.MissingListDamaged {
		filePics = append(filePics, assetsListDamaged)
	}
	wholeFile := len(filePics)
	for _, p := range im.FilePictures {
		if im.PicturesUnreadable {
			break // the line for the file's pictures as a whole says what shows and what to do
		}
		filePics = append(filePics, p.Line())
	}
	check = append(check, filePics...)
	check = append(check, importRemovalLines(outsideRemoval(im))...)
	check = append(check, store.RefusedAddressLines(store.RefusedAddressesOf(outsideRemoval(im)), false)...)
	lookAt, changesNothing := store.ImportChangeLines(im.Changes, importApps[format])
	lookAt = append(lookAt, importCategoryLines(im)...)
	for _, n := range im.PicturesUnused {
		nothing = append(nothing, fmt.Sprintf("The picture %s in the file wasn't brought in, because nothing you imported "+
			"uses it. Nothing to do.", plainerr.Quoted(n)))
	}
	for _, k := range im.KeptHere {
		nothing = append(nothing, fmt.Sprintf("The built-in %s %s kept the name and category you gave it here, "+
			"instead of the file's. Nothing to do.", listThing(k.List), plainerr.Quoted(k.Name)))
	}
	if im.CopiesLeft != "" {
		slog.Warn("import: HOPS's temporary copies of pictures were left in the data folder", "component", "import", "detail", im.CopiesLeft)
		nothing = append(nothing, "HOPS couldn't remove some of its own temporary copies of the pictures it copied in; "+
			"they are in its data folder, and HOPS removes them the next time it copies pictures in. Nothing to do.")
	}

	line := sum.line()
	said := []string{importFrom(format) + strings.ToLower(line[:1]) + line[1:]}
	say := func(s string) {
		if s = strings.TrimPrefix(s, ". "); s != "" {
			said = append(said, s)
		}
	}
	say(broughtInWords(im.Counts.FontAwesome))
	if im.IconsMatched > 0 {
		say("Auto-match icons gave " + counted.Words(im.IconsMatched, "tile an icon that matches its name",
			"tiles an icon that matches their names"))
	}
	say(picturesAddedWords(im.Icons, im.Backgrounds))
	say(categoriesAddedWords(im.IconCategories.Added, im.BackgroundCategories.Added))
	if im.IconMatchFailed != "" {
		slog.Warn("import: Auto-match icons couldn't run", "component", "import", "detail", im.IconMatchFailed)
	}
	problems := len(check) - len(filePics)
	if im.IconMatchFailed != "" {
		problems++
	}
	say(notCarriedWords(problems, len(v2Check)))
	if im.PicturesUnreadable {
		say("HOPS couldn't read the file's pictures, so none were added; what to do is listed below, under " + groupCheckThese)
	}
	if im.MissingListDamaged {
		say("The file's list of the pictures it couldn't include is damaged, so HOPS can't say which are missing; " +
			"what to do is listed below, under " + groupCheckThese)
	}
	if n := len(filePics) - wholeFile; n > 0 {
		// The file's pictures counted by themselves, as the old import said them (review 3.6c list r12, R12-3).
		say(counted.Words(n, "picture from the file couldn't be added", "pictures from the file couldn't be added") +
			"; " + listedBelow(n, groupCheckThese))
	}
	if n := len(lookAt); n > 0 {
		say(counted.Words(n, "thing changed as it came in", "things changed as they came in") + "; " + listedBelow(n, groupLookAt))
	}
	say(v2NothingWords(len(v2Nothing)))
	unusedPics := len(im.PicturesUnused)
	say(notCarriedNothingWords(len(nothing) + len(changesNothing) - unusedPics))
	if unusedPics > 0 {
		// Counted by themselves, as the old import counted the pictures nothing imported uses (review 3.6c list r11,
		// R11-2; r12, R12-3).
		say(counted.Words(unusedPics, "picture in the file wasn't brought in, because nothing you imported uses it",
			"pictures in the file weren't brought in, because nothing you imported uses them") + "; " +
			listedBelow(unusedPics, groupNothingToDo))
	}

	resp := map[string]any{
		"success":               true,
		"message":               strings.Join(said, ". ") + ".",
		"imported":              len(names),
		"dashboards":            nonNil(names),
		"summary":               sum,
		"counts":                im.Counts,
		"iconsMatched":          im.IconsMatched,
		"notCarried":            nonNil(check),
		"changes":               nonNil(lookAt),
		"changesNothingToDo":    nonNil(changesNothing),
		"notCarriedNothingToDo": nonNil(nothing),
		"v2NothingToDo":         nonNil(v2Nothing),
	}
	if im.IconMatchFailed != "" {
		resp["iconMatchFailed"] = true
	}
	return resp
}

// importedDefaultView is what became of the dashboard HOPS 2's "Default view" opened (the first of the file's at that
// address, as configdoc names it): its name here now, or "" when it wasn't imported (Skip).
func importedDefaultView(v2 []configdoc.V2Global, im *store.Imported) *store.ImportedDashboard {
	now := &store.ImportedDashboard{}
	for _, g := range v2 {
		if g.Setting != configdoc.V2DefaultView || g.Dashboard == "" {
			continue
		}
		for _, d := range im.Dashboards {
			if configdoc.V2SameView(g.Value, d.UsualPath) {
				now.Name = d.Name
				break
			}
		}
	}
	return now
}

// importedAtWords is what goes in brackets after a dashboard's one quoted name when the clash rule gave it another
// name or address (review 3.6c list r10, R10-1): where it is, and why, from what was really taken (takenWords); ""
// when it kept both. The rule moves the name and the address together, so when only one was taken (or was a HOPS page)
// the other's number is said too; when both were, both reasons are said and nothing more. A Keep both's name is taken by the choice itself, so only a taken address is its reason.
func importedAtWords(d store.DashboardImported, keptBoth bool) string {
	if d.Name == d.Usual && d.Path == d.UsualPath {
		return ""
	}
	t := d.ImportTaken
	if keptBoth {
		t.NameTaken = false
	}
	why := takenWords(t, d.Usual, d.UsualPath)
	switch {
	case why == "":
		return fmt.Sprintf(" (at %s)", d.Path)
	case keptBoth:
		return fmt.Sprintf(" (at %s, because %s)", d.Path, why)
	case !t.NameTaken && !t.PathTaken && t.Page == "": // only its address's parts: made one, with no number
		return fmt.Sprintf(" (at %s, because %s)", d.Path, why)
	case !t.NameTaken:
		return fmt.Sprintf(" (at %s, because %s; its name has the same number)", d.Path, why)
	case !t.PathTaken && t.Page == "":
		return fmt.Sprintf(" (at %s, because %s; its address has the same number)", d.Path, why)
	}
	return fmt.Sprintf(" (at %s, because %s)", d.Path, why)
}

// addsAsWords is the preview's line for a dashboard of the file (called name, at path) that Add puts at another name
// and address (the clash rule): what it will be called and where, and why.
func addsAsWords(name, path string, at store.ImportPlaced) string {
	why := takenWords(at.ImportTaken, name, path)
	if why == "" {
		return fmt.Sprintf("It will be %s at %s.", plainerr.Quoted(at.Name), at.Path)
	}
	return fmt.Sprintf("%s, so it will be %s at %s.", strings.ToUpper(why[:1])+why[1:], plainerr.Quoted(at.Name), at.Path)
}

// takenWords is why the clash rule moved a dashboard called name at path, naming only what was really taken (its name,
// its address, or both) and by what: a dashboard of yours, or another dashboard in the file, or one of HOPS's own pages
// or files for its address; "" for nothing. When both were taken, both reasons are said. A name that is one of yours is said as yours
// ("you already have a dashboard called …"), never as the name taken by itself. An address of several parts is said
// first, and what was taken of it is its one part (store.ImportTaken.Parts).
func takenWords(t store.ImportTaken, name, path string) string {
	partsWhy := ""
	if t.Parts {
		partsWhy = path + ` has a "/" in the middle, which HOPS can't open`
		path = configdoc.OnePartAddress(path)
	}
	yours := func(by string) string {
		if by == "" {
			by = name
		}
		return by
	}
	var nameWhy, pathWhy string
	switch {
	case !t.NameTaken:
	case t.NameInFile:
		nameWhy = plainerr.Quoted(name) + " is already taken by another dashboard in the file"
	default:
		nameWhy = "you already have a dashboard called " + plainerr.Quoted(yours(t.NameTakenBy))
	}
	pathBy := ""
	switch {
	case t.Page != "":
		pathWhy = t.Page + " is " + configdoc.HOPSOwnWords(t.Page)
	case !t.PathTaken:
	case t.PathInFile:
		pathBy = "another dashboard in the file"
	case t.PathTakenBy != "":
		pathBy = "your dashboard " + plainerr.Quoted(t.PathTakenBy)
	default:
		pathBy = "one of your dashboards"
	}
	if pathBy != "" {
		pathWhy = fmt.Sprintf("%s is already taken by %s", path, pathBy)
	}
	if partsWhy != "" {
		if pathWhy != "" {
			partsWhy += ", and " + pathWhy
		}
		pathWhy = partsWhy
	}
	switch {
	case nameWhy == "":
		return pathWhy
	case pathWhy == "":
		return nameWhy
	case t.Parts:
		return nameWhy + ", and " + pathWhy
	case t.Page == "" && t.NameInFile && t.PathInFile:
		return fmt.Sprintf("%s and %s are already taken by another dashboard in the file", plainerr.Quoted(name), path)
	case t.Page == "" && !t.NameInFile && !t.PathInFile && t.PathTakenBy != "" && t.PathTakenBy == t.NameTakenBy:
		return fmt.Sprintf("you already have a dashboard called %s at %s", plainerr.Quoted(yours(t.NameTakenBy)), path)
	case t.Page == "" && t.NameInFile:
		return fmt.Sprintf("%s, and %s by %s", nameWhy, path, pathBy)
	}
	return nameWhy + ", and " + pathWhy
}

// listThing is "icon" or "background" for a list ("icons", "backgrounds").
func listThing(list string) string {
	if list == "backgrounds" {
		return "background"
	}
	return "icon"
}

// listPage is the Settings page of a list.
func listPage(list string) string {
	if list == "backgrounds" {
		return "Settings › Backgrounds"
	}
	return "Settings › Icons"
}

// importMissingLines: each entry whose picture wasn't in the file (nor here), and what now shows instead; unused, those
// nothing imported used (nothing changed).
func importMissingLines(missing []store.ImportMissing) (out, unused []string) {
	for _, m := range missing {
		thing := listThing(m.List)
		if m.Name != "" { // none only in a file changed by hand
			thing += " " + plainerr.Quoted(m.Name)
		}
		if m.Refusal != "" && m.Uses == 0 {
			unused = append(unused, refusedPictureLine(m, thing))
			continue
		}
		if m.Refusal != "" {
			out = append(out, refusedPictureLine(m, thing)+lookLostWords(m))
			continue
		}
		if m.Uses == 0 {
			unused = append(unused, fmt.Sprintf("The %s wasn't in the file, and nothing you imported uses it. "+
				"Nothing to do.", thing))
			continue
		}
		now := missingNow(m)
		if m.Key != "" {
			out = append(out, fmt.Sprintf("The built-in %s isn't in this HOPS (the file was made by a newer HOPS), so "+
				"%s. To put it back: update this HOPS, then import the file again; or upload a picture on %s and choose it where it was used.",
				thing, now, listPage(m.List))+lookLostWords(m))
			continue
		}
		out = append(out, fmt.Sprintf("The %s wasn't in the file, so %s. To put it back: upload it again on %s, "+
			"then choose it where it was used.", thing, now, listPage(m.List))+lookLostWords(m))
	}
	return out, unused
}

// lookLostWords ends the line of an icon that a tab or note lost its icon background or icon opacity with; "" for none.
func lookLostWords(m store.ImportMissing) string {
	if !m.LookLost {
		return ""
	}
	return " A tab or note that used it also lost any icon background or icon opacity it had: choose that again when you " +
		"choose its icon."
}

// missingNow is what the places that used m now show: "the 2 places that used it now have no background".
func missingNow(m store.ImportMissing) string {
	if m.List == "backgrounds" {
		return "the " + counted.Words(m.Uses, "place that used it now has no background", "places that used it now have no background")
	}
	words, mixed := store.LostIconPlaces(m.Uses, m.Tiles)
	if mixed {
		return words
	}
	return "the " + words
}

// refusedPictureLine: an entry whose picture an upload's checks refused, why, and what now shows instead (or, when
// nothing imported used it, that there is nothing to do).
func refusedPictureLine(m store.ImportMissing, thing string) string {
	head := fmt.Sprintf("The %s couldn't be added: %s.", thing, strings.TrimSuffix(m.Refusal, "."))
	if m.Uses == 0 {
		return head + " Nothing you imported uses it. Nothing to do."
	}
	return fmt.Sprintf("%s %s. To use the picture, add it with %s, then choose it where it was used.", head,
		plainerr.Capital(missingNow(m)), uploadClicks(m.List))
}

// uploadClicks is the Upload button of a list, on its Settings page.
func uploadClicks(list string) string {
	if list == "backgrounds" {
		return "Upload backgrounds on Settings › Backgrounds"
	}
	return "Upload icons on Settings › Icons"
}

// outsideRemoval is the import's record of removed pictures without the file's own (store.Imported.FilePictures), which
// have a line each: what the summary line counts are the pictures at other websites HOPS couldn't copy.
func outsideRemoval(im *store.Imported) *store.Removal {
	if im.Removal == nil || len(im.FilePictures) == 0 {
		return im.Removal
	}
	own := map[string]bool{}
	for _, p := range im.FilePictures {
		own[p.Ref] = true
	}
	rm := *im.Removal
	rm.Pictures = nil
	for _, p := range im.Removal.Pictures {
		if !own[p.Address] {
			rm.Pictures = append(rm.Pictures, p)
		}
	}
	return &rm
}

// importRemovalLines: the pictures an older file held at other websites, or named but didn't carry, that the import
// removed (store.Imported.Removal), counted, with why and where they are listed.
func importRemovalLines(rm *store.Removal) []string {
	if rm == nil || len(rm.Pictures) == 0 {
		return nil
	}
	n := len(rm.Pictures)
	why := store.RemovalWhyBracketsOf(rm.Pictures[0].Reason, n)
	for _, p := range rm.Pictures[1:] {
		if store.RemovalWhyBracketsOf(p.Reason, n) != why {
			why = "" // more than one reason: each picture's own line has its own
		}
	}
	// Where each was used, and what to do, is each its own line under You may want to look at (the conversion's).
	return []string{fmt.Sprintf("HOPS couldn't copy %s the file uses into HOPS%s, so %s removed. Where %s used is "+
		"listed below, under %s, and on Settings › Database › Removed pictures.",
		counted.Words(n, "picture", "pictures"), why, wasWere(n, "it was", "they were"), wasWere(n, "it was", "each was"),
		groupLookAt)}
}

// importCategoryLines: the categories the file uses that this HOPS doesn't have, and those added without their icon.
func importCategoryLines(im *store.Imported) []string {
	var out []string
	for _, c := range im.UnknownCategories {
		out = append(out, fmt.Sprintf("%s from the file %s in the category %s, which this HOPS doesn't have, so %s "+
			"without it (one of yours is in Uploads). To put one in another category: on %s, change its Category.",
			counted.Words(c.Entries, listThing(c.List), listThing(c.List)+"s"), wasWere(c.Entries, "was", "were"), plainerr.Quoted(c.Name),
			wasWere(c.Entries, "it came in", "they came in"), listPage(c.List)))
	}
	for _, c := range im.CategoriesWithoutIcon {
		out = append(out, fmt.Sprintf("The category %s came in without its icon, a built-in icon this HOPS doesn't have. "+
			"To give it one: on %s, click Manage categories.", plainerr.Quoted(c.Name), listPage(c.List)))
	}
	return out
}

// leftOutAddressLines are the lines for the tiles and away addresses an import leaves out because a save refuses them
// (store/import_addresses.go), in the old import's words (Task 151; addressLines), or none.
func leftOutAddressLines(a store.ImportAddresses) []string {
	var tiles, away []addressLeftOut
	for _, l := range a.Tiles {
		tiles = append(tiles, addressLeftOut{l.Dashboard, l.Tile, converters.TileAddressProblem(l.Address)})
	}
	for _, l := range a.Away {
		why := strings.Replace(converters.TileAddressProblem(l.Address), "its address", "its away address", 1)
		away = append(away, addressLeftOut{l.Dashboard, l.Tile, why})
	}
	return addressLines(tiles, away, a.Dashboards)
}
