package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/converters"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"gopkg.in/yaml.v3"
)

// What the admin chose for each imported dashboard. A dashboard whose name is
// already used gets Replace, Keep both or Skip; any other gets Add or Skip.
const (
	importAdd     = "add"
	importReplace = "replace"
	importKeep    = "keep"
	importSkip    = "skip"
)

// Export types an import reads: one dashboard, every dashboard ("Export all"),
// and the older full export (its dashboards are what is imported).
var importableExportTypes = map[string]bool{"single-dashboard": true, "dashboards": true, "full": true}

// notADashboardFile names a file that is plainly something else (a backup),
// so the refusal says what it is and what was expected. "" when it is not
// recognised here (format detection then decides).
// A SQLite file is not refused here: it may be Heimdall's database, and its reader says whether it
// is a HOPS backup (heimdallDatabaseProblem).
func notADashboardFile(data []byte) string {
	const expected = " Import reads a dashboard export (one dashboard or Export all) or a Homer, Dashy or Heimdall file."
	switch {
	case bytes.HasPrefix(data, []byte{0x1f, 0x8b}):
		return "This file is a compressed archive, such as a HOPS backup download, not a dashboard export. Restore a backup in Settings › Backups." + expected
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		return "This file is a zip archive, not a dashboard export." + expected
	}
	return ""
}

// exportTypeProblem refuses a HOPS export (JSON or YAML) that is not of a
// type import reads.
func exportTypeProblem(data []byte) string {
	var env struct {
		ExportType *string `json:"exportType" yaml:"exportType"`
	}
	if json.Unmarshal(data, &env) != nil {
		env.ExportType = nil
		if yaml.Unmarshal(data, &env) != nil {
			return "" // unreadable: decoding the envelope says why
		}
	}
	if env.ExportType == nil {
		return "" // no type: the dashboards list decides
	}
	if importableExportTypes[*env.ExportType] {
		return ""
	}
	return fmt.Sprintf("This HOPS file is a %q export, not a dashboard export. Import reads a single-dashboard export or an Export all file.", *env.ExportType)
}

// unreadableFileProblem says why a file whose format was not recognised
// can't be read, when that is known: it is empty, it is a HOPS export of a
// schema version this HOPS doesn't read (a newer HOPS made it), or it looks
// like JSON but is damaged or incomplete. "" leaves "unknown format".
func unreadableFileProblem(data []byte) string {
	if len(bytes.TrimSpace(data)) == 0 {
		return "the file is empty. Choose the exported file again; if it is empty on disk, export it again."
	}
	if why := exportVersionProblem(data); why != "" {
		return why
	}
	return damagedJSONProblem(data)
}

// exportVersionProblem names a HOPS export envelope (JSON or YAML) whose
// schemaVersion is not the one this HOPS reads.
func exportVersionProblem(data []byte) string {
	var env struct {
		Format        string `json:"format" yaml:"format"`
		SchemaVersion any    `json:"schemaVersion" yaml:"schemaVersion"`
	}
	if json.Unmarshal(data, &env) != nil {
		env.Format, env.SchemaVersion = "", nil
		if yaml.Unmarshal(data, &env) != nil {
			return ""
		}
	}
	if env.Format != "hops-export" {
		return ""
	}
	var n float64
	switch v := env.SchemaVersion.(type) {
	case int:
		n = float64(v)
	case float64:
		n = v
	default:
		return fmt.Sprintf("this HOPS export has no readable schema version, so it can't be imported (this HOPS reads schema version %d). Export it again.", configdoc.SchemaVersion)
	}
	if n > configdoc.SchemaVersion {
		return fmt.Sprintf("this export was made by a newer HOPS (export schema version %v; this HOPS reads schema version %d). Update HOPS, then import it again.", n, configdoc.SchemaVersion)
	}
	if n == configdoc.SchemaVersion {
		return "" // this version: something else is wrong with it
	}
	return fmt.Sprintf("this HOPS export is at schema version %v, which this HOPS can't read (it reads schema version %d).", n, configdoc.SchemaVersion)
}

// damagedJSONProblem names a file that starts like JSON (after any byte
// order mark and white space) but does not parse, in plain words; where it goes wrong, in the parser's own words,
// is for the log only (review 3.6c list r6, R6-6).
func damagedJSONProblem(data []byte) string {
	body := bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	body = bytes.TrimLeft(body, " \t\r\n")
	if len(body) == 0 || (body[0] != '{' && body[0] != '[') {
		return ""
	}
	var v any
	err := json.Unmarshal(body, &v)
	if err == nil {
		return ""
	}
	var se *json.SyntaxError
	if !errors.As(err, &se) {
		return ""
	}
	skipped := int64(len(data) - len(body))
	slog.Info("import: damaged JSON", "component", "import", "error", se.Error(), "offset", se.Offset+skipped, "size", len(data))
	return "this file looks like JSON but is damaged or incomplete, so HOPS can't read it. It may have been cut off " +
		"while it was downloaded or copied: export it again, or choose another file."
}

// nameKey is how dashboard names are compared for a clash: case and outer
// spaces don't count.
func nameKey(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// importRow is one imported dashboard as the admin sees it before choosing.
type importRow struct {
	Index int            `json:"index"`
	Name  string         `json:"name"`
	Path  string         `json:"path"`
	Tabs  int            `json:"tabs"`
	Clash *importClashTo `json:"clash"`
	// UnknownFields says which of its fields HOPS doesn't recognise (they are
	// imported, never dropped); empty when there are none.
	UnknownFields string `json:"unknownFields,omitempty"`
	// MovesTo is the address it will have when added, when that isn't its own (its own is taken,
	// or is a HOPS page): importPathFor, as the import does it. TakenBy says by what.
	MovesTo string `json:"movesTo,omitempty"`
	TakenBy string `json:"takenBy,omitempty"`
	// CopyBackgrounds and CopyIcons: how many of its pictures are on other sites and will be copied
	// into HOPS as it is imported (Task 155/156 fix round 2, M8: the dialog counts only the
	// dashboards not skipped).
	CopyBackgrounds int `json:"copyBackgrounds,omitempty"`
	CopyIcons       int `json:"copyIcons,omitempty"`
}

// previewAddresses fills each row's MovesTo and TakenBy: where a dashboard with no name clash will
// be once added, in file order (each added one takes its address), the way the import does it.
func previewAddresses(stored configdoc.Obj, imported []configdoc.Obj, rows []importRow) {
	taken := map[string]bool{}
	byPath := map[string]string{}
	for _, d := range storedDashboards(stored) {
		if p, ok := d["path"].(string); ok {
			taken[normPath(p)] = true
			byPath[normPath(p)] = dashboardLabel(d)
		}
	}
	for i, d := range imported {
		if rows[i].Clash != nil {
			continue // the admin chooses; Replace keeps the stored one's address
		}
		p, _ := d["path"].(string)
		pa := importPathFor(taken, p)
		if pa.path != p {
			rows[i].MovesTo = pa.path
			switch {
			case pa.page != "":
				rows[i].TakenBy = "a HOPS page"
			case byPath[normPath(p)] != "":
				rows[i].TakenBy = fmt.Sprintf("your dashboard %q", byPath[normPath(p)])
			default:
				rows[i].TakenBy = "another dashboard in this file"
			}
		}
		taken[normPath(pa.path)] = true
	}
}

// importClashTo is the stored dashboard with the same name.
type importClashTo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// importRows lists the imported dashboards, each with the stored dashboard
// whose name it matches (the first one, in display order), if any.
func importRows(stored configdoc.Obj, imported []configdoc.Obj) []importRow {
	byName := map[string]configdoc.Obj{}
	existing, _ := stored["dashboards"].([]any)
	for _, e := range existing {
		if em, ok := e.(configdoc.Obj); ok {
			n, _ := em["name"].(string)
			if _, seen := byName[nameKey(n)]; !seen {
				byName[nameKey(n)] = em
			}
		}
	}
	rows := make([]importRow, len(imported))
	for i, d := range imported {
		name, _ := d["name"].(string)
		path, _ := d["path"].(string)
		tabs, _ := d["tabs"].([]any)
		rows[i] = importRow{Index: i, Name: dashboardLabel(d), Path: path, Tabs: len(tabs)}
		if em, ok := byName[nameKey(name)]; ok && name != "" {
			id, _ := em["id"].(string)
			p, _ := em["path"].(string)
			rows[i].Clash = &importClashTo{ID: id, Name: dashboardLabel(em), Path: p}
		}
	}
	return rows
}

// parseImportTargets reads the targets form field sent with choices: for
// each dashboard, the id of the stored dashboard the preview said it clashes
// with ("" for none), so a Replace or Keep both is of the dashboard the
// admin saw, never whichever has that name by the time of the import.
func parseImportTargets(raw string, n int) ([]string, *apiError) {
	if raw == "" {
		return nil, newAPIError(http.StatusBadRequest, "Not imported: the choices came without the targets (the clashes the file was checked against). Check the file again. Nothing was imported.")
	}
	var ts []string
	if err := json.Unmarshal([]byte(raw), &ts); err != nil {
		return nil, newAPIError(http.StatusBadRequest, "Not imported: this page sent the import choices in a form HOPS can't read. Reload the page and try again.")
	}
	if len(ts) != n {
		return nil, newAPIError(http.StatusBadRequest, choicesDontMatch(n))
	}
	return ts, nil
}

// choicesDontMatch refuses choices (or the clashes they were made against) that don't cover each of the file's n
// dashboards: from the reader's side, in counted words, with what to do (review 3.6c list r4, R4-4; only an old or
// changed page sends such a list).
func choicesDontMatch(n int) string {
	return "Not imported: the choices on this page don't match the file, which has " + counted.Words(n, "dashboard", "dashboards") +
		". Nothing was imported. Click Cancel, then on Settings › Dashboards click Import, choose the file and make your choices again."
}

// parseImportChoices reads the choices form field: a JSON list with one
// choice per imported dashboard, in file order. Absent means the API caller
// made no choices (nil, nil).
func parseImportChoices(raw string, n int) ([]string, *apiError) {
	if raw == "" {
		return nil, nil
	}
	var cs []string
	if err := json.Unmarshal([]byte(raw), &cs); err != nil {
		return nil, newAPIError(http.StatusBadRequest, "Not imported: this page sent the import choices in a form HOPS can't read. Reload the page and try again.")
	}
	if len(cs) != n {
		return nil, newAPIError(http.StatusBadRequest, choicesDontMatch(n))
	}
	for i, c := range cs {
		switch c {
		case importAdd, importReplace, importKeep, importSkip:
		default:
			return nil, newAPIError(http.StatusBadRequest, fmt.Sprintf("Not imported: %q is not a choice for dashboard %d (use add, replace, keep or skip). Nothing was imported.", c, i+1))
		}
	}
	return cs, nil
}

// checkChoices makes sure each choice fits the dashboards as stored now: a
// name clash needs Replace, Keep both or Skip, anything else Add or Skip, and
// the clash must be with the stored dashboard the preview showed (targets).
// A mismatch means the dashboards changed since the file was checked (409).
func checkChoices(rows []importRow, cs, targets []string) *apiError {
	replacing := map[string]string{}
	for i, row := range rows {
		c := cs[i]
		if row.Clash != nil && c == importAdd {
			return newAPIError(http.StatusConflict, fmt.Sprintf("Not imported: a dashboard called %q already exists. Choose Replace, Keep both or Skip for it. Nothing was imported.", row.Clash.Name))
		}
		if row.Clash == nil && (c == importReplace || c == importKeep) {
			return newAPIError(http.StatusConflict, fmt.Sprintf("Not imported: no dashboard is called %q any more, so it can't be replaced or kept alongside. Check the file again. Nothing was imported.", row.Name))
		}
		// Only hand-edited data has a dashboard without an id; Replace or
		// Keep both could not tell which dashboard it means.
		if row.Clash != nil && row.Clash.ID == "" && (c == importReplace || c == importKeep) {
			return newAPIError(http.StatusConflict, fmt.Sprintf("Not imported: the stored dashboard called %q has no id, so it can't be replaced or kept alongside. Choose Skip for it, or restore a backup from before it was damaged (Settings › Backups). Nothing was imported.", row.Clash.Name))
		}
		now := ""
		if row.Clash != nil {
			now = row.Clash.ID
		}
		if c != importSkip && now != targets[i] {
			return newAPIError(http.StatusConflict, fmt.Sprintf("Not imported: the dashboard %q clashes with is not the one it did when the file was checked (it was changed or replaced since). Please check the file again. Nothing was imported.", row.Name))
		}
		if c == importReplace {
			if other, dup := replacing[row.Clash.ID]; dup {
				return newAPIError(http.StatusBadRequest, fmt.Sprintf("Not imported: %q and %q in the file would both replace %q. Choose Replace for one only. Nothing was imported.", other, row.Name, row.Clash.Name))
			}
			replacing[row.Clash.ID] = row.Name
		}
	}
	return nil
}

// keepBothNames gives each Keep both row its new name: the next free number
// against the stored names and every name the import itself will store (the
// Add and Replace rows, whatever their place in the file), so it never
// depends on file order and never repeats a name.
func keepBothNames(stored configdoc.Obj, imported []configdoc.Obj, cs []string) map[int]string {
	taken := map[string]bool{}
	existing, _ := stored["dashboards"].([]any)
	for _, e := range existing {
		if em, ok := e.(configdoc.Obj); ok {
			n, _ := em["name"].(string)
			taken[nameKey(n)] = true
		}
	}
	for i, d := range imported {
		if cs[i] == importAdd || cs[i] == importReplace {
			taken[nameKey(dashboardLabel(d))] = true
		}
	}
	out := map[int]string{}
	for i, d := range imported {
		if cs[i] == importKeep {
			name := nextFreeName(dashboardLabel(d), taken)
			taken[nameKey(name)] = true
			out[i] = name
		}
	}
	return out
}

// checkImportChoices runs every refusal the choices can bring against the
// stored document: the clashes and targets, and the length of each Keep both
// name. It runs before the pre-import backup (so a refused import takes none)
// and again inside the write, against the document as it is then.
func checkImportChoices(stored configdoc.Obj, imported []configdoc.Obj, cs, targets []string) ([]importRow, map[int]string, *apiError) {
	rows := importRows(stored, imported)
	if ae := checkChoices(rows, cs, targets); ae != nil {
		return nil, nil, ae
	}
	names := keepBothNames(stored, imported, cs)
	for i, name := range names {
		if utf8.RuneCountInString(name) > MaxDashboardNameRunes {
			return nil, nil, newAPIError(http.StatusBadRequest, fmt.Sprintf("Not imported: Keep both would name the copy of %q %q, which is longer than %d characters. Choose Replace or Skip for it. Nothing was imported.", dashboardLabel(imported[i]), name, MaxDashboardNameRunes))
		}
	}
	return rows, names, nil
}

// assetsOnlyFor returns importedConfig with its embedded pictures (and the
// list of pictures the export could not read) narrowed to those the given
// dashboards use, so a skipped dashboard's pictures are not restored.
func assetsOnlyFor(importedConfig configdoc.Obj, dashboards []configdoc.Obj) configdoc.Obj {
	list := make([]any, len(dashboards))
	for i, d := range dashboards {
		list[i] = d
	}
	used := map[string]bool{}
	for _, ref := range collectLocalAssetRefs(configdoc.Obj{"dashboards": list}) {
		used[ref] = true
	}
	out := configdoc.Obj{}
	for k, v := range importedConfig {
		out[k] = v
	}
	if assets, ok := importedConfig["assets"].(map[string]interface{}); ok {
		kept := map[string]interface{}{}
		for k, v := range assets {
			if used[k] {
				kept[k] = v
			}
		}
		out["assets"] = kept
	}
	if missing, ok := importedConfig[missingAssetsKey].([]interface{}); ok {
		kept := []interface{}{}
		for _, m := range missing {
			mm, _ := m.(map[string]interface{})
			if p, _ := mm["path"].(string); p == "" || used[p] {
				kept = append(kept, m) // a malformed entry is still reported
			}
		}
		out[missingAssetsKey] = kept
	}
	return out
}

// nextFreeName is name with the next free number, "Home (2)", "Home (3)", …
func nextFreeName(name string, taken map[string]bool) string {
	for n := 2; ; n++ {
		cand := fmt.Sprintf("%s (%d)", name, n)
		if !taken[nameKey(cand)] {
			return cand
		}
	}
}

// freshIDs gives the dashboard, its tabs and every folder and tile a new
// random id, for a Keep both copy that shares nothing with the original.
func freshIDs(d configdoc.Obj) *apiError {
	set := func(o configdoc.Obj, kind string) *apiError {
		id, ae := newNodeID(kind)
		if ae != nil {
			return ae
		}
		o["id"] = id
		return nil
	}
	if ae := set(d, "dashboard"); ae != nil {
		return ae
	}
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		if tm, ok := t.(configdoc.Obj); ok {
			if ae := set(tm, "tab"); ae != nil {
				return ae
			}
		}
	}
	var failed *apiError
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		kind, _ := n["kind"].(string)
		if kind == "" {
			kind = "node"
		}
		if ae := set(n, kind); ae != nil {
			failed = ae
			return false
		}
		return true
	})
	return failed
}

// importSummary is what an import did, for the result the admin sees.
type importSummary struct {
	Added    []string        `json:"added"`
	Replaced []string        `json:"replaced"`
	Renamed  []importRenamed `json:"renamed"`
	Skipped  []string        `json:"skipped"`
	// addedAt and renamedAt are each added (or kept-both) dashboard's address note (importedAt), for the sentence only.
	addedAt, renamedAt []string
}

// add records a dashboard added as name, with its address note.
func (s *importSummary) add(name, at string) {
	s.Added, s.addedAt = append(s.Added, name), append(s.addedAt, at)
}

// keep records a dashboard kept beside one of the same name: from its name in the file, to its name now.
func (s *importSummary) keep(from, to, at string) {
	s.Renamed, s.renamedAt = append(s.Renamed, importRenamed{From: from, To: to}), append(s.renamedAt, at)
}

type importRenamed struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func newImportSummary() importSummary {
	return importSummary{Added: []string{}, Replaced: []string{}, Renamed: []importRenamed{}, Skipped: []string{}}
}

// line is the summary in one sentence, each part counted as the lead without choices is ("added 2 dashboards, "Home",
// "Work""; review 3.6c list r11, R11-12).
func (s importSummary) line() string {
	var parts []string
	dashboards := func(n int) string { return counted.Words(n, "dashboard", "dashboards") }
	if len(s.Added) > 0 {
		parts = append(parts, fmt.Sprintf("added %s, %s", dashboards(len(s.Added)), strings.Join(quotedAt(s.Added, s.addedAt), ", ")))
	}
	if len(s.Replaced) > 0 {
		parts = append(parts, fmt.Sprintf("replaced %s, %s", dashboards(len(s.Replaced)), strings.Join(quoted(s.Replaced), ", ")))
	}
	for i, r := range s.Renamed {
		at := ""
		if i < len(s.renamedAt) {
			at = s.renamedAt[i]
		}
		parts = append(parts, fmt.Sprintf("kept both, the new one is %q%s", r.To, at))
	}
	if len(s.Skipped) > 0 {
		parts = append(parts, fmt.Sprintf("skipped %s, %s", dashboards(len(s.Skipped)), strings.Join(quoted(s.Skipped), ", ")))
	}
	if len(parts) == 0 {
		return "Nothing was imported"
	}
	line := strings.Join(parts, "; ")
	return strings.ToUpper(line[:1]) + line[1:]
}

// maxUnknownListed caps how many unrecognised fields one dashboard's line names.
const maxUnknownListed = 10

// unknownFieldsText says, in words, which settings of one imported dashboard HOPS doesn't know: kept, never
// dropped, but nothing uses them, so nothing the admin sees changes (review 3.6c list r9, R9-1: Nothing to do; the
// edit-mode notice's and the upgrade list's "a setting … HOPS doesn't know"). done picks the tense: after the import,
// or in the preview before it. "" when there are none.
func unknownFieldsText(fs []configdoc.UnknownField, done bool) string {
	if len(fs) == 0 {
		return ""
	}
	one := len(fs) == 1
	what := counted.Words(len(fs), "setting HOPS doesn't know", "settings HOPS doesn't know")
	var verb string
	switch {
	case done && one:
		verb = "was kept as it was, though nothing uses it"
	case done:
		verb = "were kept as they were, though nothing uses them"
	case one:
		verb = "will be kept as it is, though nothing will use it"
	default:
		verb = "will be kept as they are, though nothing will use them"
	}
	var places []string
	for _, f := range fs[:min(len(fs), maxUnknownListed)] {
		places = append(places, f.Where)
	}
	list := strings.Join(places, "; ")
	if more := len(fs) - len(places); more > 0 {
		list += "; and " + counted.Text(more) + " more"
	}
	text := fmt.Sprintf("%s %s: %s", what, verb, list)
	if done {
		text += ". Nothing you see has changed. Nothing to do."
	}
	return text
}

func quoted(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = fmt.Sprintf("%q", s)
	}
	return out
}

// heimdallDatabaseProblem says why a SQLite file couldn't be read as Heimdall's database. A database over the import's
// limits is refused by tooBigRefusal before this, with the ending for that limit (review 3.6c list r17, R17-1).
func heimdallDatabaseProblem(err error) string {
	const expected = " Import reads a dashboard export (one dashboard or Export all) or a Homer, Dashy or Heimdall file."
	var fe *converters.FormatError
	switch {
	case errors.As(err, &fe):
		return fe.Error()
	case errors.Is(err, converters.ErrHOPSDatabase):
		return "This file is a HOPS backup (the whole app), not a dashboard export. Restore it in Settings › Backups." + expected
	case errors.Is(err, converters.ErrNotHeimdallDatabase):
		return "This file is a database, but not Heimdall's app.sqlite (it has no Heimdall apps in it), so there is nothing HOPS can import from it. A HOPS backup is restored in Settings › Backups." + expected
	case errors.Is(err, converters.ErrUnsafeDatabase):
		why := strings.TrimPrefix(err.Error(), converters.ErrUnsafeDatabase.Error()+": ")
		return "This file looks like Heimdall's app.sqlite, but HOPS won't read it: " + why + ". A database Heimdall made never has that. Stop Heimdall, copy app.sqlite again and import the copy."
	case errors.Is(err, converters.ErrDamagedDatabase):
		return "This database file is damaged or incomplete, so HOPS can't read it. If it is Heimdall's app.sqlite, stop Heimdall, copy the file again and import the copy. A HOPS backup is restored in Settings › Backups, not imported here."
	}
	slog.Warn("couldn't read a database file given to import", "component", "import", "error", err)
	return "HOPS couldn't read this database file, so nothing was imported. Check that it is Heimdall's app.sqlite, copied whole, then give it to HOPS again."
}
