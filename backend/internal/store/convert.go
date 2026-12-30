package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"log/slog"
	"math"
	"net/url"
	"path"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/sampleplace"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// The converter (design §5; plan phase 2.1): today's dashboards document, in any released form, into
// the model, with every change listed (design §5.3).
//
//   - The middle step is today's in-memory pipeline, unchanged: 2.x through
//     configdoc.MigrateV2WithLayout (with its closing layout report), 3.0/3.1 (layout 2)
//     through configdoc.UpgradeLayout, each checked by its own verifier, to today's 3.2 form (layout
//     3). R22: no other form has code of its own (an older-form file at layout 3, which no release
//     wrote, is refused by the import: import_old.go).
//   - The last step (convertDocument) turns that one form into the model: kinds; icons and
//     backgrounds to pointers, a picture of yours through the one door (pictures.go); backgrounds to
//     choices; decision 4's hidden values dropped; the 2.x leftovers removed; an old folder colour
//     background turned into the folder's colour (ruling "folder colour"); colours to #rgb/#rrggbb or
//     dropped; values clamped. Every one is a Change, a fact (convert_words.go): nothing is dropped
//     quietly (R2). Every key of the document is taken as it is read, and a key nobody read is listed
//     as a setting HOPS doesn't know.
//   - It never fetches (R1, tenet 10): a picture at another website is whatever the one-time pass
//     (Task 195's rules; plan phase 2.3) copied in beforehand, which OldPictures says. A picture kept
//     inside the data (a data: address) is decoded here, bounded, through the same door.
//   - A dashboard it can't repair is refused, in plain words, before anything uses it: the result is
//     checked with the rules a Save keeps. ConvertAndSave does the pictures and every dashboard inside
//     the one transaction it is given, so a refusal or a failure anywhere leaves nothing written.
//
// The start-up upgrade runs it (upgrade.go), and an import of an older file runs ConvertAny (import_old.go).

// OldPicture is a picture an old reference points at.
type OldPicture struct {
	Bytes []byte
	// Name is its entry's name, if the old data had one; empty: an icon is named after the tile using it
	// (iconNamesOf), anything else (or an icon nothing named uses) gets the file's name.
	Name string
	// Ref, when set, is the entry the picture already is in this list (brought in through the door, in the
	// same transaction, by the data folder's conversion, phase 2.3): the converter points at it as it is,
	// with no second trip through the door, so a picture used by a dashboard isn't listed as "the same
	// picture as" its own entry. Bytes are then not needed.
	Ref string
	// Unusable, when set, is why the picture can't be kept (reasonNotAddress, reasonEmptyFile,
	// reasonNotAPicture): the converter removes it and lists it with that reason, worded as everywhere else.
	Unusable string
	// NotCopied, for a picture at another website that isn't there (found false), is why the one-time copy
	// didn't bring it in (one of RemovalReasons; "" when HOPS didn't try).
	NotCopied string
}

// OldPictures finds what an old picture reference points at, without fetching anything: a picture
// of yours in the old data folder ("/icons/upload-1.png", "/backgrounds/a.jpg"), or a picture at
// another website that the one-time pass copied in. list is "icons" or "backgrounds". found false:
// it isn't there (the picture is removed and listed). err: it couldn't look, which is never "it isn't
// there" (R2); the conversion stops. It is never asked for a data: picture (the converter reads those).
type OldPictures interface {
	Picture(list, ref string) (pic OldPicture, found bool, err error)
}

// uploadChecked is OldPictures whose pictures arrive from outside HOPS's own data (an import's file, or a copy made
// from another website for it), so each gets an upload's checks before the door: the bytes to keep (an icon as an
// upload keeps it), or the upload's reason in words. The upgrade's copies from other websites get the same checks
// (folderPictures.UploadCheck); its pictures of HOPS's own data keep their bytes.
type uploadChecked interface {
	UploadCheck(list, ref string, b []byte) ([]byte, error)
}

// Converted is a document as the model, and every change made on the way.
type Converted struct {
	Dashboards []*Dashboard // in the dashboards list's order (Position set)
	// InFile is, for each of Dashboards, its place in the document's dashboards list (0 the first): the list's order
	// is by each one's order field, so a choice made for the file's n-th dashboard is paired by this, never by the
	// place in Dashboards.
	InFile  []int
	Changes []Change
	// Added are the pictures of the old data brought in through the door as new entries of yours (not one already
	// here, not one copied from another website, not one kept inside an address), each once, in the order first used:
	// an import counts them in its lead (import_old.go), as the old import did.
	Added []AddedPicture
}

// AddedPicture is one picture a conversion added: its list ("icons" or "backgrounds") and its entry's name.
type AddedPicture struct{ List, Name string }

// ConvertAndSave converts doc (any released form) and saves every dashboard, all inside tx, the
// transaction the caller gives (WithPictures's, whose add brings the pictures in): one transaction for
// the pictures and every dashboard (design §5.2 step 6), so a refusal or a failure anywhere leaves
// nothing (the caller rolls back). It answers each dashboard as stored.
func ConvertAndSave(ctx context.Context, tx *sql.Tx, add *Adder, doc configdoc.Obj, pics OldPictures) (*Converted, []*Tree, error) {
	conv, err := ConvertAny(doc, add, pics)
	if err != nil {
		return nil, nil, err
	}
	var trees []*Tree
	for _, d := range conv.Dashboards {
		tree, err := saveConverted(ctx, tx, d)
		if err != nil {
			var refused *Refusal
			if errors.As(err, &refused) {
				return nil, nil, &ConvertRefusal{Problems: factsOnly(refused.Problems)}
			}
			return nil, nil, err
		}
		trees = append(trees, tree)
	}
	return conv, trees, nil
}

// ConvertAny converts a dashboards document of any released form (2.x, 3.0/3.1; or one already in this HOPS's layout,
// which no release wrote and the import refuses in an older-form file: Task 3.12 b9b): the
// middle step (CurrentForm), then convertDocument. It doesn't change doc. With add nil it is a dry run (an import's
// preview): no picture is brought in, and each one pics has is taken as there (dryRunRef).
func ConvertAny(doc configdoc.Obj, add *Adder, pics OldPictures) (*Converted, error) {
	return convertAny(doc, add, pics, false, nil)
}

// convertForImport is ConvertAny for an import's file: an address of one of HOPS's own pages is kept as the file has
// it, for the import's clash rule, which moves it to the next free one with its name ("Settings (2)" at /settings-2)
// and says so; the import refused an address with spaces or a character that can't be used before (importAddressFits).
// names: the file's dashboards' names (dashboardNames), worked out over the whole file, so one skipped changes no other's.
func convertForImport(doc configdoc.Obj, names []string, add *Adder, pics OldPictures) (*Converted, error) {
	return convertAny(doc, add, pics, true, names)
}

func convertAny(doc configdoc.Obj, add *Adder, pics OldPictures, importing bool, names []string) (*Converted, error) {
	current, middle, err := CurrentForm(doc)
	if err != nil {
		return nil, err
	}
	out, err := convertDocument(current, add, pics, importing, !configdoc.IsV3(doc), names)
	if err != nil {
		return nil, err
	}
	// The middle step's changes go first, placed where the converter found their thing.
	for i := range middle {
		if middle[i].Place.Kind == "" && middle[i].ID != "" {
			middle[i].Place = out.placeOf[middle[i].ID]
		}
	}
	// One count of 2.x leftovers: the middle step's and the converter's together.
	var changes []Change
	left := 0
	for _, ch := range append(middle, out.Changes...) {
		if ch.Kind == ChangeLeftovers {
			left += ch.Count
			continue
		}
		changes = append(changes, ch)
	}
	if left > 0 {
		changes = append(changes, Change{Kind: ChangeLeftovers, Count: left})
	}
	out.Changes = changes
	return &out.Converted, nil
}

// ConvertRefusal is data the conversion can't use, with every reason as a fact in plain words; nothing
// was changed (the caller's transaction rolls back any picture brought in).
type ConvertRefusal struct {
	Problems []Problem
	// HOPSFault: HOPS's own conversion failed its own check, which no data makes happen: HOPS's fault, never the
	// file's or the data's (Plain and convertImportRefused say so, ask for a report and point to Settings › Logs).
	HOPSFault bool
	// from: the release whose data HOPS couldn't convert ("HOPS 2", "HOPS 3.0 or 3.1"; couldntConvert), so an import
	// says it of the file, and the start-up of your data; "" for a refusal of a value of the data.
	from string
	// atImport: what to do at an import, in place of choosing another file (importOtherFile); "" for that.
	atImport string
}

func (r *ConvertRefusal) reasons() string {
	parts := make([]string, len(r.Problems))
	for i, p := range r.Problems {
		parts[i] = p.Rule
		if p.Where != "" { // "" is the whole data: the sentence is already about it
			parts[i] = p.Where + ": " + p.Rule
		}
	}
	return strings.Join(parts, "; ")
}

// Plain is the refusal at start-up: the upgrade stopped and HOPS keeps the data as it was.
func (r *ConvertRefusal) Plain() string {
	if r.HOPSFault {
		return "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: " + ownCheckFound +
			". This is a fault in HOPS, not in your data: please report it in " + plainerr.ReportWhere + ". " +
			plainerr.LogsHaveReason
	}
	return "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: " + r.reasons()
}

// ownCheckFound: HOPS's own conversion of older dashboards failed HOPS's own check (the old import's words).
const ownCheckFound = "HOPS's own check of the converted dashboards found a problem HOPS can't put right"

// ownCheckFileFault: whose fault that is at an import, and what to do (the old import's words).
const ownCheckFileFault = "This is a fault in HOPS, not in your file: please report it in " + plainerr.ReportWhere + ". " +
	plainerr.LogsHaveReason

// ownCheckRefusal: HOPS's own conversion failed its own check (err, the technical side, for Settings › Logs).
func ownCheckRefusal(err error) *ConvertRefusal {
	r := convertRefusal("", ownCheckFound, err.Error())
	r.HOPSFault = true
	return r
}

// Detail is the technical side of each reason.
func (r *ConvertRefusal) Detail() string { return (&Refusal{Problems: r.Problems}).Detail() }

func (r *ConvertRefusal) Error() string { return r.Plain() }

// couldntConvert: HOPS couldn't bring the data of an older release (from: "HOPS 2", "HOPS 3.0 or 3.1") to the form it
// uses now; detail is the technical side. At start-up it is said of your data, at an import of the file
// (convertImportRefused).
func couldntConvert(from, detail string) *ConvertRefusal {
	r := convertRefusal("", "HOPS couldn't convert your "+from+" data to the form it uses now", detail)
	r.from = from
	return r
}

func convertRefusal(where, rule, detail string) *ConvertRefusal {
	return &ConvertRefusal{Problems: []Problem{{Where: where, Rule: rule, Detail: detail}}}
}

// factsOnly keeps a save rule's fact and drops what it tells an editor to do ("…; choose another",
// "…; reload the page and make the change again"): at an upgrade or an import there is no editor to do
// it in.
func factsOnly(ps []Problem) []Problem {
	out := make([]Problem, len(ps))
	for i, p := range ps {
		fact, _, _ := strings.Cut(p.Rule, "; ")
		out[i] = Problem{Where: p.Where, Rule: fact, Detail: p.Detail}
	}
	return out
}

// CurrentForm brings doc to today's 3.2 form (layout 3) through configdoc's own steps, unchanged,
// each checked by its own verifier, and lists what they did. A form HOPS doesn't know (a newer
// HOPS's data) is refused, nothing changed.
func CurrentForm(doc configdoc.Obj) (configdoc.Obj, []Change, error) {
	var out []Change
	if !configdoc.IsV3(doc) {
		if v, has := doc["schemaVersion"]; has && v != nil && fmt.Sprint(v) != "2" {
			return nil, nil, convertRefusal("", "it is from a HOPS this one doesn't know (perhaps a newer one)",
				"schemaVersion "+trunc(fmt.Sprint(v)))
		}
		v3, renames, sizes, lu, err := configdoc.MigrateV2WithLayout(doc)
		if err != nil {
			return nil, nil, couldntConvert("HOPS 2", err.Error())
		}
		if r := unknownTextColour(v3); r != nil { // the data's, never HOPS's own check's fault (wording round W6)
			return nil, nil, r
		}
		err = configdoc.VerifyMigrationFull(doc, v3, renames, sizes)
		if v2CheckForTest != nil {
			err = v2CheckForTest(doc, v3)
		}
		if v2LayoutForTest != nil {
			lu = v2LayoutForTest(lu)
		}
		if err != nil {
			return nil, nil, ownCheckRefusal(err)
		}
		// A repeated inner reference given a new one: nothing a person keeps or shares holds these, and nothing they
		// see changes, so the upgrade's list says nothing of it (review 3.6c list r5, R5-2; Ruling R29); the log keeps it.
		for _, r := range renames {
			slog.Info("upgrade: gave a repeated id from HOPS 2 a new one", "component", "store", "old_id", r.OldID, "new_id", r.NewID)
		}
		for _, s := range sizes {
			out = append(out, Change{Kind: ChangeSizeSet, ID: s.TileID, Old: s.OldSize, New: "medium", Field: "size"})
		}
		out = append(out, layoutChanges(lu)...) // the HOPS 2 converter's closing layout upgrade (NC3)
		if doc, err = configdoc.JSONForm(v3); err != nil {
			return nil, nil, ownCheckRefusal(err)
		}
	}
	v, ok := configdoc.LayoutVersionOf(doc)
	switch {
	case ok && v == configdoc.LayoutVersion:
		return doc, out, nil
	case ok && v == configdoc.UpgradesFromLayoutVersion:
		if r := layoutBoundsRefusal(doc); r != nil {
			return nil, nil, r
		}
		up, lu, err := configdoc.UpgradeLayout(doc)
		var le *configdoc.LayoutUpgradeError
		if errors.As(err, &le) {
			return nil, nil, layoutUpgradeRefusal(doc, le)
		}
		if err == nil {
			err = configdoc.VerifyLayoutUpgrade(doc, up)
		}
		if err == nil {
			// The converter reads the one form stored data has: a step that wrote Go numbers in memory
			// (a folder grown, what it pushed aside, the columns) is read like any stored number.
			up, err = configdoc.JSONForm(up)
		}
		if err != nil {
			return nil, nil, couldntConvert("HOPS 3.0.0, 3.0.1 or 3.1.0", err.Error())
		}
		return up, append(out, layoutChanges(lu)...), nil
	}
	return nil, nil, convertRefusal("", "its layout is from a HOPS this one doesn't know (perhaps a newer one)",
		"layoutVersion "+trunc(fmt.Sprint(doc[configdoc.LayoutVersionKey])))
}

// unknownTextColour refuses HOPS 2 data holding a text colour HOPS 2's editors never offered (they offer Auto, Light
// and Dark; its server kept any text, so only data edited by hand holds another, such as a colour code): the data's
// fault, said of the place by its name, never by the colour's code (R4), with what to do at an import (wording round
// W6; 3.1.0 named the folder in its refusal too). Nil when every text colour is one of them.
func unknownTextColour(v3 configdoc.Obj) *ConvertRefusal {
	var r *ConvertRefusal
	configdoc.Walk(v3, func(dash, tab configdoc.Obj, _ []configdoc.Obj, node configdoc.Obj) bool {
		raw, has := node["textColor"]
		if s, ok := raw.(string); !has || (ok && slices.Contains(configdoc.TextColors, s)) {
			return true
		}
		kind := "tile"
		if node["kind"] == "folder" {
			kind = "folder"
		}
		where := fmt.Sprintf("the %s %q on the %q tab of the dashboard %q", kind, nameOr(rawString(node, "name")),
			nameOr(rawString(tab, "name")), nameOr(rawString(dash, "name")))
		r = convertRefusal(where, "its text colour isn't one HOPS 2 offered (Auto, Light or Dark), so HOPS can't tell "+
			"how to show it", fmt.Sprintf("%q: textColor is %s", rawString(node, "id"), trunc(fmt.Sprintf("%q", fmt.Sprint(raw)))))
		r.atImport = "To import it: in the HOPS the file came from, choose Auto, Light or Dark as that " + kind + "'s text " +
			"colour, export the dashboards again, and import that file"
		return false
	})
	return r
}

// layoutBoundsRefusal refuses 3.0/3.1 data with a dashboard over a size limit before the layout upgrade walks it,
// as a save checks the limits first, in a save's words (boundRule). nil: none is.
func layoutBoundsRefusal(doc configdoc.Obj) *ConvertRefusal {
	dashes, _ := doc["dashboards"].([]any)
	for _, d := range dashes {
		dm, _ := d.(configdoc.Obj)
		if b, reached := configdoc.BoundCrossed(dm); b != configdoc.BoundNone {
			return convertRefusal(rawDashWhere(dm), boundRule(b), boundDetail(b, reached))
		}
	}
	return nil
}

// layoutUpgradeRefusal is a 3.0/3.1 dashboard whose layout couldn't be upgraded, in the reader's words: which
// dashboard, which tab when it is one tab's, and why; the technical side goes to Detail. The dashboard is the
// sentence's subject ("… couldn't be brought up to date"), as the old import said it.
func layoutUpgradeRefusal(doc configdoc.Obj, le *configdoc.LayoutUpgradeError) *ConvertRefusal {
	var dash, tab configdoc.Obj
	if dashes, _ := doc["dashboards"].([]any); le.Dashboard >= 0 && le.Dashboard < len(dashes) {
		dash, _ = dashes[le.Dashboard].(configdoc.Obj)
	}
	if tabs, _ := dash["tabs"].([]any); le.Tab >= 0 && le.Tab < len(tabs) {
		tab, _ = tabs[le.Tab].(configdoc.Obj)
	}
	why := "it isn't laid out the way HOPS 3.0.0, 3.0.1 and 3.1.0 wrote their dashboards"
	if tab != nil {
		// A grid of the wrong width too: its columns are grid units, said only in Detail (R4).
		why = "its " + quotedText(nameOr(rawString(tab, "name"))) + " tab isn't laid out the way HOPS 3.0.0, 3.0.1 and 3.1.0 wrote their tabs"
	}
	return convertRefusal("", rawDashWhere(dash)+" couldn't be brought up to date for this HOPS, because "+why, le.Error())
}

// rawDashWhere names a dashboard of the data, "Untitled" when it has no name.
func rawDashWhere(d configdoc.Obj) string {
	return fmt.Sprintf("the dashboard %q", nameOr(rawString(d, "name")))
}

// Test seam (tenet 2: nil, and doing nothing, unless a test sets it): v2LayoutForTest replaces the HOPS
// 2 conversion's closing layout report, which no valid HOPS 2 data makes say anything (its groups hold
// no folders), so a test can check the HOPS 2 path lists it.
var v2LayoutForTest func(configdoc.LayoutUpgrade) configdoc.LayoutUpgrade

// layoutChanges lists what a layout upgrade did. Its 2.x leftovers join the converter's count.
func layoutChanges(lu configdoc.LayoutUpgrade) []Change {
	var out []Change
	for _, g := range lu.FoldersGrown {
		ch := Change{Kind: ChangeFolderGrown, ID: g.FolderID, Field: "placement",
			Old: fmt.Sprintf("%d×%d", g.OldW, g.OldH), New: fmt.Sprintf("%d×%d", g.NewW, g.NewH)}
		for _, m := range g.Moved {
			ch.Moved = append(ch.Moved, MovedItem{ID: m.ID, Name: m.Name, Kind: m.Kind, X: m.X, Y: m.Y})
		}
		out = append(out, ch)
	}
	if lu.InnerFoldersClosed > 0 {
		out = append(out, Change{Kind: ChangeInnerClosed, Count: lu.InnerFoldersClosed})
	}
	for _, id := range lu.TextColorsShown {
		out = append(out, Change{Kind: ChangeTextColourShown, ID: id, Field: "textColor"})
	}
	for _, id := range lu.TextColorsShownOutline {
		out = append(out, Change{Kind: ChangeTextColourShown, ID: id, Field: "textColor", outline: true})
	}
	if lu.LegacyKeysCleared > 0 {
		out = append(out, Change{Kind: ChangeLeftovers, Count: lu.LegacyKeysCleared})
	}
	return out
}

// conversion is convertDocument's result with what ConvertAny needs besides.
type conversion struct {
	Converted
	placeOf map[string]Place // an id → its place
}

const v2CustomCSSKey = configdoc.V2CustomCSS

// v2SettingLabels are HOPS 2's own labels for its settings.
var v2SettingLabels = map[string]string{
	configdoc.V2ThemeMode:    `"Theme"`,
	configdoc.V2CustomCSS:    `"Custom CSS"`,
	configdoc.V2SearchHotkey: `"Search hotkey"`,
	configdoc.V2DefaultView:  `"Default view"`,
}

// v2Globals are the keys of HOPS 2's top-level theme and settings that V2GlobalsNotCarried reads.
var v2Globals = map[string][]string{"theme": {"mode", "customCss"}, "settings": {"searchHotkey", "defaultView"}}

// importing: an import's (convertForImport): an address of one of HOPS's own pages is left for the import's clash rule.
// fromV2: doc is HOPS 2 data the middle step brought to this form (the converter counts what HOPS 2 alone wrote: leftover).
// names: each dashboard's name (dashboardNames); nil to work them out from doc.
func convertDocument(doc configdoc.Obj, add *Adder, pics OldPictures, importing, fromV2 bool, names []string) (*conversion, error) {
	if v, ok := configdoc.LayoutVersionOf(doc); !configdoc.IsV3(doc) || !ok || v != configdoc.LayoutVersion {
		return nil, convertRefusal("", "it isn't in HOPS 3.2.0's form, which this step converts", "want schemaVersion 3, layoutVersion 3")
	}
	raw, has := doc["dashboards"]
	list, isList := raw.([]any)
	if has && raw != nil && !isList {
		return nil, convertRefusal("", "its dashboards aren't a list HOPS can read", fmt.Sprintf("dashboards is %T", raw))
	}
	if err := configdoc.VerifyIDs(doc); err != nil {
		return nil, convertRefusal("", "it isn't laid out the way HOPS 3.2.0 keeps it", err.Error())
	}
	c := &converter{add: add, pics: pics, done: map[string]resolved{}, placeOf: map[string]Place{},
		pathWhy: map[string]string{}, pathOld: map[string]string{}, importing: importing, iconNames: iconNamesOf(doc), fromV2: fromV2}
	top := c.open(Place{}, "", doc)
	top.take("schemaVersion")
	top.take(configdoc.LayoutVersionKey)
	top.take("dashboards")
	for _, g := range configdoc.V2GlobalsNotCarried(doc) {
		ch := Change{Kind: ChangeV2Setting, Field: g.Setting, Old: g.Value}
		if g.Setting == configdoc.V2CustomCSS {
			ch.Old = nil // never the CSS itself
		}
		if g.Dashboard != "" {
			ch.New = g.Dashboard
		}
		c.note(ch)
	}
	// HOPS 2's own theme and settings: the four V2GlobalsNotCarried reads are listed above when not at
	// HOPS 2's default; any other key in them is a setting HOPS doesn't know.
	for _, k := range []string{"theme", "settings"} {
		if sub := top.sub(k, Place{}); sub != nil {
			for _, g := range v2Globals[k] {
				sub.take(g)
			}
			sub.prefix = k + "."
			sub.done()
		}
	}
	type ranked struct {
		d     *Dashboard
		order float64
		at    int // its place in the document's list
	}
	var all []ranked
	paths := map[string]bool{}
	var pathless []*Dashboard
	if names == nil {
		names = dashboardNames(list)
	}
	for at, x := range list {
		o, _ := x.(configdoc.Obj)
		d, order, err := c.dashboard(o, names[at], paths)
		if err == nil {
			err = c.failed
		}
		if err != nil {
			return nil, err
		}
		if d.Path == "" {
			pathless = append(pathless, d)
		}
		all = append(all, ranked{d, order, at})
	}
	if len(list) == 0 {
		c.note(Change{Kind: ChangeNoDashboards}) // normally there are some (R2): said, never quiet
	}
	// A dashboard with no address of its own opened at /<its id> (the routes look for an address, then
	// an id), so that is its address now (controller, 2026-11-29). If another dashboard has that one, it
	// gets the first free /<id>-<n>, listed so. One whose address the address rule refuses (reasonAddressUnusable)
	// is given one the same way; an id the rule refuses too gives /dashboard (then /dashboard-<n>). One whose address
	// has several parts (reasonAddressOnePart) is given that address in one part (then <it>-<n>).
	for _, d := range pathless {
		base, reason := "/"+d.ID, c.pathWhy[d.ID]
		if reason == reasonAddressOnePart {
			base = configdoc.OnePartAddress(configdoc.OneAddressForm(c.pathOld[d.ID]))
		}
		if DashboardAddressProblem(base) != "" { // an id the address rule refuses (HOPS 2 kept any): a plain one instead
			base, reason = "/dashboard", reasonAddressUnusable
		}
		p := base
		for n := 2; paths[p]; n++ {
			p = fmt.Sprintf("%s-%d", base, n)
			if reason != reasonAddressUnusable && reason != reasonAddressOnePart {
				reason = reasonAddressTakenAgain
			}
		}
		paths[p] = true
		d.Path = p
		ch := Change{Kind: ChangeAddressGiven, Place: c.placeOf[d.ID], ID: d.ID, Field: "path", Reason: reason, New: p}
		if reason == reasonAddressUnusable || reason == reasonAddressOnePart {
			ch.Old = c.pathOld[d.ID]
		}
		c.note(ch)
	}
	top.done()
	if c.leftovers > 0 {
		c.note(Change{Kind: ChangeLeftovers, Count: c.leftovers})
	}
	// Dashboards in today's order: by order where it is a number, the document's order otherwise.
	sort.SliceStable(all, func(a, b int) bool { return all[a].order < all[b].order })
	out := &conversion{placeOf: c.placeOf}
	for i, r := range all {
		r.d.Position = i
		// A folder below its minimum in data already in today's form (a file made by hand, or stored before the
		// minimum) is made big enough and said, never refused (b12q); an older layout's were grown by its upgrade.
		c.changes = append(c.changes, growUndersizedFolders(r.d, func(_ *Tab, f *Item) Place { return c.placeOf[f.ID] })...)
		if err := checkDashboardWith(r.d, nil, keptChoices{links: keptIn(r.d).links}); err != nil { // the old data's addresses stay as they were
			var refused *Refusal
			if errors.As(err, &refused) {
				return nil, &ConvertRefusal{Problems: factsOnly(refused.Problems)}
			}
			return nil, err
		}
		out.Dashboards = append(out.Dashboards, r.d)
		out.InFile = append(out.InFile, r.at)
	}
	out.Changes, out.Added = c.changes, c.added
	return out, nil
}

type converter struct {
	add       *Adder
	pics      OldPictures
	done      map[string]resolved // list+old reference → what it became
	changes   []Change
	added     []AddedPicture
	leftovers int
	placeOf   map[string]Place
	pathWhy   map[string]string
	pathOld   map[string]string // a dashboard's address the rule refuses (reasonAddressUnusable, reasonAddressOnePart), by its id
	importing bool              // an import's conversion (convertForImport)
	fromV2    bool              // HOPS 2 data, brought to this form by the middle step (leftover, fromV2Leftover)
	iconNames map[string]string // an icon address → the name of the tile using it (iconNamesOf)
	dash      string            // the dashboard being converted
	failed    error             // the first failure (couldn't look for a picture, the door failed): the conversion stops
	// noPictures: the tile being read is one the import leaves out for its address (leavesOutRefusedTiles): none of
	// its pictures is brought in.
	noPictures bool
}

// resolved is an old picture reference, converted once however often it is used.
type resolved struct {
	ref    string // the new pointer; "" = removed
	change Change // what happened, if anything (place and field filled per use)
}

func (c *converter) note(ch Change) { c.changes = append(c.changes, ch) }

// fail keeps the first failure while converting: the conversion stops on it.
func (c *converter) fail(err error) {
	if c.failed == nil {
		c.failed = err
	}
}

// rd is one object of the document being read: each key is taken out as it is read; done lists what
// nobody read.
type rd struct {
	c      *converter
	place  Place
	id     string
	prefix string // a field's name as listed: "theme." for HOPS 2's theme
	o      configdoc.Obj
}

func (c *converter) open(p Place, id string, o configdoc.Obj) *rd {
	cp := configdoc.Obj{}
	for k, v := range o {
		cp[k] = v
	}
	return &rd{c: c, place: p, id: id, o: cp}
}

func (x *rd) take(k string) any {
	v := x.o[k]
	delete(x.o, k)
	return v
}

// change is a Change at x's place.
func (x *rd) change(kind, field string) Change {
	return Change{Kind: kind, Place: x.place, ID: x.id, Field: field}
}

// DataPictureMark stands for a picture kept inside the old data (a data: address) in a change: its size and
// fingerprint, never its bytes (a stored listing stays small).
type DataPictureMark struct {
	Bytes  int    `json:"dataPictureBytes"`
	SHA256 string `json:"dataPictureSha256"`
}

// fact is a value as a change stores it: a picture kept inside the data becomes its mark.
func fact(v any) any {
	if s, ok := v.(string); ok && isDataAddress(s) {
		sum := sha256.Sum256([]byte(s))
		return DataPictureMark{Bytes: len(s), SHA256: hex.EncodeToString(sum[:])}
	}
	return v
}

// done lists each key nobody read as a setting HOPS doesn't know.
func (x *rd) done() {
	var left []string
	for k := range x.o {
		left = append(left, k)
	}
	sort.Strings(left)
	for _, k := range left {
		ch := x.change(ChangeUnknownField, x.prefix+k)
		ch.Old = fact(x.o[k])
		x.c.note(ch)
	}
}

// unknown lists a value HOPS doesn't know or of the wrong type: removed, or (readAs) still read as it
// did.
func (x *rd) unknown(field, readAs string, v any) {
	ch := x.change(ChangeUnknownValue, field)
	ch.Reason, ch.Old = readAs, fact(v)
	x.c.note(ch)
}

// hidden lists a value decision 4 doesn't keep, and what hid it.
func (x *rd) hidden(field, reason string, v any) {
	ch := x.change(ChangeHidden, field)
	ch.Reason, ch.Old = reason, fact(v)
	x.c.note(ch)
}

// leftover counts a 2.x leftover removed, when it is there at all: a key HOPS 2 wrote and no HOPS 3 release wrote
// itself (so in 3.0 or 3.1 data too it can only have come from HOPS 2), which HOPS 3 never used. The report counts
// them: "… settings left over from HOPS 2, which HOPS 3 never used …" (Task 5.B1b, W1: only what is true).
func (x *rd) leftover(k string) {
	if v, has := x.o[k]; has {
		delete(x.o, k)
		if v != nil {
			x.c.leftovers++
		}
	}
}

// fromV2Leftover is leftover for a key that HOPS 3.0 and 3.1 wrote too (a note's showStatus, a status check's
// interval): counted only in HOPS 2 data, where it is HOPS 2's; in 3.0 or 3.1 data it is unused, removed as unused.
func (x *rd) fromV2Leftover(k string) {
	if x.c.fromV2 {
		x.leftover(k)
		return
	}
	x.unused(k)
}

// unused removes a key that an older HOPS 3 wrote itself (or HOPS 2 too) and nothing uses, whose meaning, if it
// had one, is kept elsewhere: an item's or a tab's order (the order HOPS keeps them in), a status check's type (always
// http, HOPS's only kind), a place's z or a place inside a folder (the folder lays its items out). It is never a
// setting anyone chose, so it is neither counted nor listed (MESSAGES: no message about what the reader never had).
func (x *rd) unused(k string) {
	delete(x.o, k)
}

// empty: a value that holds nothing (nil, "", false, an empty list, or an object of such values), so
// dropping it loses nothing.
func empty(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case bool:
		return !t
	case []any:
		return len(t) == 0
	case configdoc.Obj:
		for _, e := range t {
			if !empty(e) {
				return false
			}
		}
		return true
	}
	return false
}

// text is key's text; a value of another type is listed and read as "".
func (x *rd) text(k string) string {
	v := x.take(k)
	s, ok := v.(string)
	if v != nil && !ok {
		x.unknown(k, "", v)
	}
	return s
}

// flag is key's yes/no; absent or null is def; another type is listed and read as def.
func (x *rd) flag(k string, def bool) bool {
	v := x.take(k)
	b, ok := v.(bool)
	if !ok {
		if v != nil {
			x.unknown(k, "", v)
		}
		return def
	}
	return b
}

// sub is key's object, read as its own rd at place p; another type is listed.
func (x *rd) sub(k string, p Place) *rd {
	v := x.take(k)
	o, ok := v.(configdoc.Obj)
	if !ok {
		if v != nil {
			x.unknown(k, "", v)
		}
		return nil
	}
	return x.c.open(p, x.id, o)
}

// choice is key's value when it is one of table.column's choices; anything else is listed and removed.
func (x *rd) choice(k, table, column string) string {
	s := x.text(k)
	if s == "" {
		return ""
	}
	cl, _ := schemaCol(table, column)
	if !slices.Contains(cl.Choices, s) {
		x.unknown(k, "", s)
		return ""
	}
	return s
}

// number is key's number, brought inside table.column's limits (listed); not a number: listed,
// removed. whole: the column holds whole numbers, so it is rounded (listed).
func (x *rd) number(k, table, column string, whole bool) *float64 {
	v := x.take(k)
	if v == nil {
		return nil
	}
	f, ok := configdoc.Number(v) // the one reader rule: a Go whole number an in-memory step wrote counts
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		x.unknown(k, "", v)
		return nil
	}
	if whole && f != math.Round(f) {
		r := math.Round(f)
		ch := x.change(ChangeRounded, k)
		ch.Old, ch.New = f, r
		x.c.note(ch)
		f = r
	}
	cl, _ := schemaCol(table, column)
	in := f
	switch cl.kind {
	case ruleRange:
		in = math.Min(math.Max(f, cl.lo), cl.hi)
	case ruleAtLeast:
		in = math.Max(f, cl.lo)
	}
	if in != f {
		ch := x.change(ChangeClamped, k)
		ch.Old, ch.New = f, in
		x.c.note(ch)
	}
	return &in
}

func (x *rd) float(k, table, column string) *float64 { return x.number(k, table, column, false) }

func (x *rd) int(k, table, column string) *int {
	f := x.number(k, table, column, true)
	if f == nil {
		return nil
	}
	i := int(*f)
	return &i
}

// colourShownForNone is the colour HOPS 3.0 to 3.2 drew for a colour background with no colour (dark slate,
// BackgroundLayer.svelte), chosen for it at the upgrade so it looks the same.
const colourShownForNone = "#1e293b"

// colour is key's colour in HOPS's one way (#rgb or #rrggbb, lower case): written another way (cssColour) it is
// rewritten (it looks the same, so it isn't listed: Task 5.B1b, S1); one that was partly see-through is kept solid, and
// one HOPS can't read is removed (both listed).
func (x *rd) colour(k string) string { return x.colourOf(k, x.text(k)) }

func (x *rd) colourOf(k, s string) string {
	if s == "" {
		return ""
	}
	n, seeThrough := cssColour(s)
	if n == "" || seeThrough {
		ch := x.change(ChangeColourDropped, k)
		ch.Old = s
		switch {
		case seeThrough:
			ch.Reason, ch.New = reasonSeeThrough, n
		case x.place.Part == PartColourBackground:
			ch.ShowsNow = reasonBehind
		}
		x.c.note(ch)
	}
	return n
}

// ---- dashboards -------------------------------------------------------------------------------

// dashboardNames is the name of each dashboard of an older document's list, by its place there: its own, or for one with
// none (every release let Rename save an empty box, or only spaces) one HOPS gives it, listed as ChangeNameGiven: its
// address's ("home" for /home), or "Dashboard 2", its place in the order, when that is empty too, numbered by the one
// clash rule (sampleplace) when another dashboard has it. Never "Untitled": no dashboard is called that (review 3.6c
// list r13, R13-10).
func dashboardNames(list []any) []string {
	names, order := make([]string, len(list)), make([]int, len(list))
	rank := make([]float64, len(list))
	taken := sampleplace.NewSampleTaken()
	for i, x := range list {
		o, _ := x.(configdoc.Obj)
		names[i], order[i], rank[i] = rawString(o, "name"), i, orderOf(o["order"])
		if strings.TrimSpace(names[i]) != "" {
			taken.AddDashboard(names[i], "")
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return rank[order[a]] < rank[order[b]] })
	for place, i := range order {
		if strings.TrimSpace(names[i]) != "" {
			continue
		}
		o, _ := list[i].(configdoc.Obj)
		name := TidyName(strings.Trim(configdoc.OnePartAddress(rawString(o, "path")), "/"), fmt.Sprintf("Dashboard %d", place+1))
		// Only the name is asked: "/-" is an address none was recorded at. Past 50 alike, the name as it is: 2 may share one.
		if free, _, err := taken.Free(name, "/-"); err == nil {
			name = free
		}
		taken.AddDashboard(name, "")
		names[i] = name
	}
	return names
}

// orderOf is a dashboard's place in the list (today's sort key), after every other when it isn't a number.
func orderOf(v any) float64 {
	if f, ok := configdoc.Number(v); ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return f
	}
	return math.Inf(1)
}

// name: the dashboard's name (dashboardNames).
func (c *converter) dashboard(o configdoc.Obj, name string, paths map[string]bool) (*Dashboard, float64, error) {
	id, _ := o["id"].(string)
	d := &Dashboard{ID: id, Name: name, Revision: 1, Tabs: []*Tab{}}
	c.dash = name
	p := Place{Kind: PlaceDashboard, Dashboard: name}
	c.placeOf[id] = p
	x := c.open(p, id, o)
	x.take("id")
	if old := x.text("name"); strings.TrimSpace(old) == "" {
		ch := x.change(ChangeNameGiven, "name")
		ch.Old, ch.New = old, name
		c.note(ch)
	}
	c.nameFits(x, d.Name)
	// What a revision is (phase 3.2): how many times the dashboard was saved. The conversion is one more save,
	// so the new revision is one past the old one: a page that read the dashboard before the upgrade holds an
	// older revision, and its save is refused as a conflict, never stored over the converted dashboard. An old
	// revision that isn't a whole number of at least 1 counts as none (the new one is 1).
	if f, ok := configdoc.Number(x.take("revision")); ok && f >= 1 && f < 1<<53 && f == math.Trunc(f) {
		d.Revision = int64(f) + 1
	}
	order := orderOf(x.take("order")) // now its position
	sent := x.text("path")
	if strings.Trim(sent, "/") != "" {
		pth := configdoc.OneAddressForm(sent) // its one form, as the routes compare it
		if why := DashboardAddressProblem(sent); why != "" &&
			!(c.importing && (configdoc.HOPSPageOf(sent) != "" || DashboardAddressParts(sent) != "")) {
			// HOPS 2.2.1 kept any address typed (and 3.0 and 3.1 carried it on): one the rule refuses is given
			// another, as one that is taken is, and listed so (never refused: the data is a release's). One whose only
			// fault is a "/" in its middle is given the same address in one part (Task 5.A3c). An import keeps an
			// address of one of HOPS's pages, or of several parts, for its own clash rule (convertForImport).
			c.pathWhy[id], c.pathOld[id] = reasonAddressUnusable, sent
			if why == DashboardAddressParts(sent) {
				c.pathWhy[id] = reasonAddressOnePart
			}
		} else if paths[pth] {
			c.pathWhy[id] = reasonAddressTaken
		} else {
			paths[pth] = true
			d.Path = pth
		}
	} else {
		c.pathWhy[id] = reasonNoAddress
	}
	d.AdminOnly = x.flag("adminOnly", false)
	d.NewItemSize = x.choice("newItemSize", "dashboards", "new_item_size")
	x.leftover("theme") // HOPS 2's dashboard colour, never used by HOPS 3
	if h := x.sub("header", p); h != nil {
		c.header(d, h)
	}
	if s := x.sub("settings", p); s != nil {
		c.dashSettings(d, s)
	}
	d.Background = c.background(x, false)
	tabs, _ := x.take("tabs").([]any)
	for _, t := range tabs {
		to, _ := t.(configdoc.Obj)
		tab, err := c.tab(to)
		if err != nil {
			return nil, 0, err
		}
		d.Tabs = append(d.Tabs, tab)
	}
	x.done()
	return d, order, nil
}

func (c *converter) header(d *Dashboard, h *rd) {
	left, title := h.text("leftText"), h.text("centerTitle")
	switch {
	case !h.flag("showLeft", true):
		d.Header.Left = "none" // the left side was switched off: it stays off (owner, 2026-11-30: "Keep it")
		if left != "" {
			h.hidden("leftText", reasonLeftOff, left)
		}
	case left != "":
		d.Header.Left, d.Header.LeftText = "own", left
	}
	switch {
	case !h.flag("showCenter", true):
		d.Header.Title = "none"
		if title != "" {
			h.hidden("centerTitle", reasonTitleOff, title)
		}
	case title != "":
		d.Header.Title, d.Header.TitleText = "own", title
	}
	h.done()
}

func (c *converter) dashSettings(d *Dashboard, s *rd) {
	switch v := s.take("statusChecksEnabled"); v {
	case nil, true: // follow the global (a dashboard can't turn checks on against it, decision 7)
	case false:
		off := false
		d.Settings.StatusChecksEnabled = &off
	default:
		s.unknown("statusChecksEnabled", reasonReadGlobal, v)
	}
	// A dashboard's own setting HOPS can't use was read as the global by the released HOPS, so it is
	// removed and said so, never clamped.
	override := func(k, column string) *int {
		v := s.take(k)
		if v == nil {
			return nil
		}
		f, ok := configdoc.Number(v)
		cl, _ := schemaCol("dashboards", column)
		if !ok || f != math.Trunc(f) || f < cl.lo || f > cl.hi {
			s.unknown(k, reasonReadGlobal, v)
			return nil
		}
		i := int(f)
		return &i
	}
	d.Settings.StatusCheckIntervalMinutes = override("statusCheckIntervalMinutes", "status_interval_minutes")
	d.Settings.StatusCheckTimeoutSeconds = override("statusCheckTimeoutSeconds", "status_timeout_seconds")
	d.Settings.EditIdleTimeoutMinutes = override("editIdleTimeoutMinutes", "edit_idle_minutes")
	if v := s.take("animatedFolderBackgrounds"); v != nil {
		if b, ok := v.(bool); ok {
			d.Settings.AnimatedFolderBackgrounds = &b
		} else {
			s.unknown("animatedFolderBackgrounds", reasonReadGlobal, v)
		}
	}
	s.done()
}

// ---- tabs and items ---------------------------------------------------------------------------

func (c *converter) tab(o configdoc.Obj) (*Tab, error) {
	id, _ := o["id"].(string)
	name, _ := o["name"].(string)
	t := &Tab{ID: id, Name: name, Items: []*Item{}}
	p := Place{Kind: PlaceTab, Dashboard: c.dash, Tab: name}
	c.placeOf[id] = p
	x := c.open(p, id, o)
	x.take("id")
	t.Name = x.text("name")
	c.nameFits(x, t.Name)
	t.Look = c.look(x, "tabs", PlaceTab, false, false)
	t.StopsStatusChecks = c.stops(x)
	t.Background = c.background(x, false)
	x.unused("order") // the tabs' order is their place in the list (3.1's own Sample wrote it too)
	if root := x.sub("root", p); root != nil {
		root.take("columns") // always 48: a constant in code
		items, err := c.items(root, t, nil)
		if err != nil {
			return nil, err
		}
		t.Items = items
		root.done()
	}
	x.done()
	return t, nil
}

// nameFits lists a dashboard's or a tab's name longer than HOPS now allows (MaxDashboardNameRunes), kept whole: HOPS 2
// had no limit, and 3.0's and 3.1's upgrades from it kept such a name (phase 3.9 b13d, controller: never shortened).
func (c *converter) nameFits(x *rd, name string) {
	if utf8.RuneCountInString(name) > MaxDashboardNameRunes {
		c.note(x.change(ChangeNameTooLong, "name"))
	}
}

// stops is a tab's or folder's status-check switch: false stops the checks here (decision 7). A value
// of the wrong type stopped them too, so it still does, and is listed.
func (c *converter) stops(x *rd) bool {
	switch v := x.take("statusChecksEnabled"); v {
	case nil, true:
		return false
	case false:
		return true
	default:
		x.unknown("statusChecksEnabled", reasonReadStopped, v)
		return true
	}
}

func (c *converter) items(container *rd, tab *Tab, folder *Item) ([]*Item, error) {
	out := []*Item{}
	kids, _ := container.take("children").([]any)
	for _, k := range kids {
		n, _ := k.(configdoc.Obj)
		it, err := c.item(n, tab, folder)
		if err != nil {
			return nil, err
		}
		if it.Script != nil && strings.TrimSpace(it.Script.Computer) == "" {
			// A remote script tile that names no computer (no release had remote script tiles, so no released file has one):
			// removed and listed, as one whose computer isn't paired here (dropUnpairedScripts; owner, 2026-11-29, F6).
			c.note(Change{Kind: ChangeScriptNoComputer, Place: c.placeOf[it.ID], ID: it.ID, New: it.Script.Action})
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

func (c *converter) item(raw configdoc.Obj, tab *Tab, folder *Item) (*Item, error) {
	id, _ := raw["id"].(string)
	name, _ := raw["name"].(string)
	it := &Item{ID: id, Name: name}
	it.Kind = configdoc.ItemKindOf(raw) // one rule with the layout step's moved items (review 3.6c list fixes, M3)
	p := Place{Kind: it.Kind, Name: name, Dashboard: c.dash, Tab: tab.Name}
	if folder != nil {
		p.Folder = folder.Name
	}
	c.placeOf[id] = p
	where := placeWords(p)
	x := c.open(p, id, raw)
	defer x.done()
	x.take("id")
	x.take("kind") // VerifyIDs: tile or folder
	it.Name = x.text("name")
	it.Description = x.text("description")
	it.Size = x.choice("size", "items", "size")
	x.unused("order") // 3.0 and 3.1 wrote it on every new tile; a folder lays its items out in their list's order
	x.fromV2Leftover("showStatus")
	tabLevel := folder == nil
	var w0, h0 *int
	if pl := x.sub("placement", p); pl != nil {
		if tabLevel {
			// A place that is there but isn't a number is refused saying so, its value in Details; "no place"
			// is only for one that is missing.
			for _, k := range []string{"x", "y"} {
				if v := pl.o[k]; v != nil {
					if f, ok := configdoc.Number(v); !ok || math.IsNaN(f) || math.IsInf(f, 0) {
						shown := trunc(plainValue(v))
						if str, isText := v.(string); isText {
							shown = quotedText(str)
						}
						return nil, convertRefusal(where, "its place on its tab isn't a whole number HOPS can use",
							"placement "+k+" "+shown)
					}
				}
			}
			px, py := pl.int("x", "items", "x"), pl.int("y", "items", "y")
			if px == nil || py == nil {
				return nil, convertRefusal(where, "it has no place on its tab", "placement x/y")
			}
			it.Placement = &Placement{X: *px, Y: *py}
			column := "wide_w"
			if it.Kind == KindFolder {
				column = "open_w"
			}
			table := map[bool]string{true: "folders", false: "note_tiles"}[it.Kind == KindFolder]
			w0, h0 = pl.int("w", table, column), pl.int("h", table, strings.Replace(column, "_w", "_h", 1))
			pl.unused("z")
		} else {
			for _, k := range []string{"x", "y", "w", "h", "z"} {
				pl.unused(k) // a place inside a folder was never used: the folder lays its items out
			}
		}
		pl.done()
	}
	switch it.Kind {
	case KindFolder:
		if err := c.folder(x, raw, it, tab, folder, w0, h0); err != nil {
			return nil, err
		}
		return it, nil
	case KindNote:
		it.Look = c.look(x, "items", KindNote, false, false)
		c.noteNoIcon(x, it)
		it.Note = c.noteTile(x)
		if tabLevel && configdoc.IsWideNote(raw) && w0 != nil && h0 != nil {
			it.Placement.W, it.Placement.H = *w0, *h0
		} else {
			c.ownBox(x, it, w0, h0)
		}
		for _, k := range []string{"url", configdoc.AwayURLKey, "openMode", "statusCheck"} {
			c.notFor(x, k, reasonNoteOpensNothing)
		}
		x.take("type")
	case KindScript:
		it.Look = c.look(x, "items", KindScript, true, false)
		s, err := c.script(x, where)
		if err != nil {
			return nil, err
		}
		it.Script = s
		c.ownBox(x, it, w0, h0)
		for _, k := range []string{"url", configdoc.AwayURLKey, "openMode", "statusCheck"} {
			c.notFor(x, k, reasonScriptRuns)
		}
		x.take("type")
	default:
		if t := x.take("type"); t != nil && t != "link" {
			x.unknown("type", reasonReadLink, t)
		}
		if _, ok := c.pics.(leavesOutRefusedTiles); ok && tileLeftOutForAddress(raw) {
			c.noPictures = true
		}
		it.Look = c.look(x, "items", KindLink, true, false)
		c.noPictures = false
		it.Link = c.link(x)
		c.ownBox(x, it, w0, h0)
	}
	return it, nil
}

// ownBox lists a tab-level tile's own width and height when they aren't its size's square (only a wide
// note and a folder keep a box of their own).
func (c *converter) ownBox(x *rd, it *Item, w, h *int) {
	if it.Placement == nil || (w == nil && h == nil) {
		return
	}
	span, _ := SizeSpan(it.Size)
	if (w != nil && *w != span) || (h != nil && *h != span) {
		x.hidden("placement", reasonTileSquare, map[string]any{"w": intOrNil(w), "h": intOrNil(h)})
	}
}

// intOrNil is a whole number as a change stores it: the number, or nil for none.
func intOrNil(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// notFor drops key, a field that kind has no use for, listing it unless it holds nothing.
func (c *converter) notFor(x *rd, k, reason string) {
	v, has := x.o[k]
	if !has {
		return
	}
	delete(x.o, k)
	if !empty(v) {
		x.hidden(k, reason, v)
	}
}

// look reads what a tab, tile and folder share; kind is the place's (PlaceTab, or the item's kind). tile: a link or
// remote script tile, which has a No icon switch. iconHidden: a folder whose icon nothing shows (decision 4), decided
// before any picture is brought in, so nothing is added to Your icons for it.
func (c *converter) look(x *rd, table, kind string, tile, iconHidden bool) Look {
	l := Look{Icon: c.icon(x, tile, iconHidden)}
	l.IconBgColor = x.colour("iconBgColor")
	l.Color = x.colour("color")
	l.Opacity = x.float("opacity", table, "opacity")
	l.TextOpacity = x.float("textOpacity", table, "text_opacity")
	l.IconOpacity = x.float("iconOpacity", table, "icon_opacity")
	// With no icon drawn there is no icon look (Task 5.A3c, owner 2026-12-20): dropped as a save drops it, and listed.
	if NoIconDrawn(kind, l.Icon) {
		why := reasonNoIconToShow
		if l.Icon == "none" && tile {
			why = reasonNoIconOn
		}
		if l.IconBgColor != "" {
			x.hidden("iconBgColor", why, l.IconBgColor)
			l.IconBgColor = ""
		}
		if l.IconOpacity != nil {
			x.hidden("iconOpacity", why, *l.IconOpacity)
			l.IconOpacity = nil
		}
	}
	// An old "auto" is the default, stored absent (decision 5): read as absent, with nothing to list.
	if x.o["textColor"] == "auto" {
		x.take("textColor")
	} else {
		l.TextColor = x.choice("textColor", table, "text_colour")
	}
	return l
}

// noteNoIcon: a note has no No icon switch (it shows its icon when it has one): a switch that was on
// beside an icon had no effect, so it is listed; on its own it held nothing.
func (c *converter) noteNoIcon(x *rd, it *Item) {
	if v := x.take("noIcon"); v == true && it.Icon != "" {
		x.hidden("noIcon", reasonNoteShowsIcon, v)
	} else if v != nil && v != true && v != false {
		x.unknown("noIcon", "", v)
	}
}

// icon reads a level's icon into one pointer. The picture (iconUrl) wins over the name (icon), and
// No icon over both, as HOPS draws them. A picture that can't be kept is nothing chosen: HOPS's generic
// icon, never No icon (controller, 2026-11-29, per the owner's ruling for removed pictures).
func (c *converter) icon(x *rd, tile, hidden bool) string {
	none := false
	if tile {
		none = x.flag("noIcon", false)
	}
	u := strings.TrimSpace(x.text("iconUrl"))
	s := strings.TrimSpace(x.text("icon"))
	switch {
	case none:
		if u != "" {
			x.hidden("iconUrl", reasonNoIconOn, u)
		}
		if s != "" {
			x.hidden("icon", reasonNoIconOn, s)
		}
		return "none"
	case hidden:
		if u != "" {
			x.hidden("iconUrl", reasonFolderIconHidden, u)
		}
		if s != "" {
			x.hidden("icon", reasonFolderIconHidden, s)
		}
		return ""
	case u != "":
		if s != "" {
			x.hidden("icon", reasonPictureIconShown, s)
		}
		return c.picture(x, "iconUrl", "icons", u, reasonGenericIcon)
	case s != "":
		if !isIconKey(s) {
			x.unknown("icon", "", s)
			return ""
		}
		return c.builtInIcon(x, "icon", s, reasonGenericIcon, "")
	}
	return ""
}

// builtInIcon is key when this HOPS has that built-in icon; otherwise it is removed and listed (ref: the picture
// address the old data named it by, or "" for a key).
func (c *converter) builtInIcon(x *rd, field, key, gone, ref string) string {
	_, ok, err := BuiltInIcon(key)
	if err != nil {
		c.fail(failure(convertFailed, "reading HOPS's built-in icons for "+trunc(key), err))
		return ""
	}
	if !ok {
		ch := x.change(ChangeBuiltInMissing, field)
		ch.Old, ch.ShowsNow, ch.pictureRef = key, gone, ref
		c.note(ch)
		return ""
	}
	return key
}

// picture converts an old picture reference (an icon's or a background's) into a pointer: a built-in
// by key, a picture of yours through the one door, a picture kept inside the data (data:) decoded
// here, a picture at another website as the one-time pass left it. "" = removed (listed, with gone:
// what shows instead).
func (c *converter) picture(x *rd, field, list, old, gone string) string {
	if list == "icons" {
		if name, ok := strings.CutPrefix(old, "/api/icons/dashboard/"); ok {
			ext := path.Ext(name)
			return c.builtInIcon(x, field, appPrefix+strings.TrimSuffix(name, ext), gone, old)
		}
		if name, ok := ownDashboardIcon(old); ok {
			ch := x.change(ChangeOutsideBuiltIn, field)
			ch.Old = old
			c.note(ch)
			return c.builtInIcon(x, field, appPrefix+name, gone, "")
		}
	} else if f, ok := strings.CutPrefix(old, "/presets/"); ok {
		if _, known := BuiltInBackground(presetPrefix + f); known {
			return presetPrefix + f
		}
		ch := x.change(ChangeBuiltInMissing, field)
		ch.Old, ch.ShowsNow, ch.pictureRef = old, gone, old
		c.note(ch)
		return ""
	}
	if c.noPictures {
		return "" // a tile the import leaves out (leavesOutRefusedTiles): nothing is brought in for it
	}
	key := list + "\x00" + old
	r, seen := c.done[key]
	if !seen {
		r = c.bringIn(list, old, x.place.thing())
		c.done[key] = r
	}
	if r.change.Kind != "" {
		ch := r.change
		ch.Place, ch.ID, ch.Field, ch.Old = x.place, x.id, field, fact(ch.Old)
		if r.ref == "" {
			ch.ShowsNow = gone // its Reason, when it has one, says why
		}
		c.note(ch)
	}
	return r.ref
}

// maxDataPicture is the most a picture kept inside the data may be: the largest upload any HOPS
// allows for its list (the settings' own maximum).
func maxDataPicture(list string) int {
	key := settings.KeyUploadMaxBytesIcon
	if list == "backgrounds" {
		key = settings.KeyUploadMaxBytesBackground
	}
	if d, ok := definitionFor(key); ok && d.Max > 0 {
		return d.Max
	}
	return 10 << 20
}

// dataPicture decodes a data: address (data:<type>[;base64],<data>). ok false: it can't be read.
func dataPicture(ref string, limit int) (b []byte, ok, tooBig bool) {
	_, rest, found := strings.Cut(ref, ",")
	head := strings.ToLower(strings.SplitN(ref, ",", 2)[0])
	if !found {
		return nil, false, false
	}
	if base64.StdEncoding.DecodedLen(len(rest)) > limit+3 {
		return nil, false, true
	}
	if strings.HasSuffix(head, ";base64") {
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rest))
		if err != nil {
			return nil, false, false
		}
		return b, len(b) > 0, len(b) > limit
	}
	s, err := url.PathUnescape(rest)
	if err != nil {
		return nil, false, false
	}
	return []byte(s), s != "", len(s) > limit
}

// bringIn brings the picture at old reference into list through the one door. thing is the name of
// what uses it (a picture kept inside the data is named after it).
func (c *converter) bringIn(list, old, thing string) resolved {
	outside := isOutside(old)
	var pic OldPicture
	if isDataAddress(old) {
		b, ok, tooBig := dataPicture(old, maxDataPicture(list))
		switch {
		case tooBig:
			return resolved{change: Change{Kind: ChangePictureUnusable, Old: old, Reason: reasonTooBig}}
		case !ok:
			return resolved{change: Change{Kind: ChangePictureUnusable, Old: old, Reason: reasonUnreadable}}
		}
		pic = OldPicture{Bytes: b, Name: "Picture from " + nameOr(thing)}
	} else {
		var found bool
		var err error
		pic, found, err = c.pics.Picture(list, old)
		if err != nil {
			c.fail(failure(convertFailed, "looking for the picture "+trunc(refShort(old)), err))
			return resolved{}
		}
		if !found {
			if outside {
				// Why the one-time copy didn't bring it in, as the lists say it (batch-2 review, W3).
				return resolved{change: Change{Kind: ChangeOutsideRemoved, Old: old, Reason: pic.NotCopied}}
			}
			return resolved{change: Change{Kind: ChangePictureMissing, Old: old}}
		}
		if pic.Unusable != "" {
			return resolved{change: Change{Kind: ChangePictureUnusable, Old: old, Reason: pic.Unusable}}
		}
		if pic.Ref != "" {
			r := resolved{ref: pic.Ref}
			if outside {
				// Brought in already, by the upgrade's lists (FolderConverted.bring): this door added nothing here.
				r.change = Change{Kind: ChangeOutsideCopied, Old: old, New: pic.Name, reused: true}
			}
			return r
		}
	}
	if ck, ok := c.pics.(uploadChecked); ok {
		// An import's picture gets exactly an upload's checks (upload_checks.go): one an upload refuses is removed and
		// listed with the upload's reason; an icon is kept as an upload keeps it.
		b, err := ck.UploadCheck(list, old, pic.Bytes)
		if err != nil {
			return resolved{change: Change{Kind: ChangePictureUnusable, Old: old, Reason: reasonNotAPicture, refusal: err.Error()}}
		}
		pic.Bytes = b
	}
	name := strings.TrimSpace(pic.Name)
	if name == "" && list == "icons" && !outside {
		// An icon file of the old data with no name of its own: named after the tile using it (iconNamesOf).
		name = c.iconNames[strings.TrimSpace(old)]
	}
	if name == "" {
		base := path.Base(pathOf(old))
		name = strings.TrimSuffix(base, path.Ext(base))
		if name == "" || name == "." || name == "/" {
			name = "Picture"
		}
	}
	if c.add == nil {
		// A dry run (an import's preview, ImportFilePreview): nothing is brought in, and the thing keeps its picture.
		return resolved{ref: dryRunRef}
	}
	_, had := c.pics.(folderPictures) // HOPS's own older data, never an import's file
	in := NewPicture{Bytes: pic.Bytes, Name: TidyName(name, "Picture"), AddedBy: originOf(old), Had: had && !outside}
	var added *Added
	var err error
	if list == "icons" {
		added, err = c.add.Icon(in)
	} else {
		added, err = c.add.Background(in)
	}
	var refused *Refused
	switch {
	case errors.As(err, &refused):
		return resolved{change: Change{Kind: ChangePictureUnusable, Old: old, Reason: reasonNotAPicture}}
	case err != nil:
		c.fail(err)
		return resolved{}
	}
	r := resolved{ref: added.Ref}
	switch {
	case outside:
		r.change = Change{Kind: ChangeOutsideCopied, Old: old, New: added.Name, reused: added.Reused}
	case added.Reused:
		r.change = Change{Kind: ChangePictureMerged, Old: old, New: added.Name}
	case isDataAddress(old):
		r.change = Change{Kind: ChangePictureFromData, Old: old, New: added.Name}
	default:
		c.added = append(c.added, AddedPicture{List: list, Name: added.Name})
	}
	return r
}

// convertFailed: the conversion couldn't finish, so nothing was changed.
const convertFailed = "The conversion stopped and changed nothing, so HOPS keeps your data as it was"

// ---- folders ----------------------------------------------------------------------------------

func (c *converter) folder(x *rd, raw configdoc.Obj, it *Item, tab *Tab, parent *Item, w0, h0 *int) error {
	// Decision 4: a folder's icon nothing shows (its title hidden, and closed it shows what's inside),
	// decided before any picture is brought in for it.
	minimised, _ := raw["minimisedIcon"].(string)
	iconHidden := raw["showTitle"] == false && minimised != "own"
	it.Look = c.look(x, "items", KindFolder, false, iconHidden)
	f := &Folder{Items: []*Item{}}
	switch v := x.take("display"); v {
	case nil, "expanded":
		f.Open = true
	case "collapsed":
	default:
		x.unknown("display", reasonReadOpen, v)
		f.Open = true
	}
	f.ContentSize = x.choice("contentSize", "folders", "content_size")
	f.ItemSizing = x.choice("itemSizing", "folders", "item_sizing")
	f.Shape = x.choice("shape", "folders", "shape")
	f.TabPosition = x.choice("tabPosition", "folders", "tab_position")
	f.MinimisedIcon = x.choice("minimisedIcon", "folders", "minimised_icon")
	f.ShowTitle = x.flag("showTitle", true)
	f.StopsStatusChecks = c.stops(x)
	if mt := x.sub("maxTiles", x.place); mt != nil {
		cols, rows := mt.int("cols", "folders", "max_cols"), mt.int("rows", "folders", "max_rows")
		mt.done()
		switch {
		case parent == nil:
			x.hidden("maxTiles", reasonInnerMaxTiles, map[string]any{"cols": intOrNil(cols), "rows": intOrNil(rows)})
		case cols == nil || rows == nil:
			x.unknown("maxTiles", "", map[string]any{"cols": intOrNil(cols), "rows": intOrNil(rows)})
		default:
			f.MaxTiles = &MaxTiles{Cols: *cols, Rows: *rows}
		}
	}
	if f.TabPosition != "" && !slices.Contains(FolderShapesWithTab, f.Shape) {
		x.hidden("tabPosition", reasonShapeNoTab, f.TabPosition)
		f.TabPosition = ""
	}
	if parent == nil {
		if w0 == nil || h0 == nil {
			return convertRefusal(placeWords(x.place), "it has no open size on its tab", "placement w/h")
		}
		it.Placement.W, it.Placement.H = *w0, *h0
	}
	// Ruling "folder colour" (owner: "Upgrade converts it (Recommended)"): an old colour background
	// becomes the folder's own colour only when it has none yet; otherwise it is dropped. Either way
	// it is listed. Its opacity (controller, 2026-11-29): the folder's own, when it has one, is kept;
	// only when it has none does the background's (below full) come with it, as "Use as folder
	// colour" did. The listing says which.
	bg := c.background(x, true)
	if bg != nil && bg.Kind == BackgroundColour {
		ch := x.change(ChangeFolderColour, "background")
		switch {
		case it.Color != "":
			ch.Kind, ch.Reason, ch.Old = ChangeFolderColourDropped, reasonHasOwnColour, bg.Color
		default:
			it.Color, ch.Old = bg.Color, bg.Color
			switch {
			case it.Opacity != nil:
				ch.Reason, ch.New = reasonOwnOpacityKept, *it.Opacity
			case bg.Opacity != nil && *bg.Opacity < 1:
				op := *bg.Opacity
				it.Opacity = &op
				ch.Reason, ch.New = reasonOpacityCarried, op
			}
		}
		c.note(ch)
		bg = nil
	}
	f.Background = bg
	if content := x.sub("content", x.place); content != nil {
		content.take("columns")
		items, err := c.items(content, tab, it)
		if err != nil {
			return err
		}
		f.Items = items
		content.done()
	}
	// Owner, 2026-11-28, "Kept while empty": a folder whose items each keep their own size keeps its one
	// size only while it is empty.
	if f.ItemSizing == "own" && f.ContentSize != "" && len(f.Items) > 0 {
		x.hidden("contentSize", reasonItemsOwnSize, f.ContentSize)
		f.ContentSize = ""
	}
	it.Folder = f
	return nil
}

// ---- backgrounds ------------------------------------------------------------------------------

// bgFields are a background's fields, the kind first.
var bgFields = []string{"type", "value", "images", "opacity", "fit", "interval", "transition", "transitionDuration",
	"overlayOpacity", "overlayBlur"}

// background reads x's background. folder: a colour background is handed back for the folder-colour
// ruling (its colour still read and checked).
func (c *converter) background(x *rd, folder bool) *Background {
	bp := x.place
	bp.Part = PartBackground
	b := x.sub("background", bp)
	if b == nil {
		return nil
	}
	defer b.done()
	if inherit := b.take("inherit"); inherit != nil && inherit != false {
		if inherit != true {
			b.unknown("inherit", reasonReadBehind, inherit)
		}
		for _, k := range bgFields {
			if v := b.take(k); !empty(v) {
				b.hidden(k, reasonUseBehind, v)
			}
		}
		return nil
	}
	kind := b.text("type")
	value := b.text("value")
	var imgs []any
	if v := b.take("images"); v != nil {
		if l, ok := v.([]any); ok {
			imgs = l
		} else {
			b.unknown("images", "", v)
		}
	}
	hide := func(k, reason string, v any) {
		if !empty(v) {
			b.hidden(k, reason, v)
		}
	}
	if kind == "color" && folder && !IsColour(strings.ToLower(strings.TrimSpace(value))) {
		// Ruling "folder colour": one that can't be read can't become the folder's colour; what went with
		// it is listed too.
		ch := x.change(ChangeFolderColourDropped, "background")
		ch.Reason, ch.Old = reasonUnreadable, value
		c.note(ch)
		for _, k := range bgFields[3:] {
			hide(k, reasonWentWithColour, b.take(k))
		}
		hide("images", reasonWentWithColour, imgs)
		return nil
	}
	out := &Background{Opacity: b.float("opacity", "background_choices", "opacity")}
	switch kind {
	case "color":
		out.Kind = BackgroundColour
		b.place.Part = PartColourBackground // its value is "its colour" in the words
		if value == "" {
			// No colour: the old page showed dark slate, so that colour is now chosen, and listed.
			out.Color = colourShownForNone
			ch := b.change(ChangeColourWritten, "value")
			ch.Reason, ch.Old, ch.New = reasonColourFilled, "", colourShownForNone
			c.note(ch)
		} else {
			out.Color = b.colourOf("value", value)
		}
		hide("images", reasonColourNoPictures, imgs)
	case "image":
		out.Kind = BackgroundPicture
		if value != "" {
			out.Picture = c.picture(b, "value", "backgrounds", value, reasonBehind)
		}
		hide("images", reasonPictureOne, imgs)
	case "slideshow":
		out.Kind = BackgroundSlideshow
		hide("value", reasonSlideshowOwn, value)
		// At most MaxSlides pictures: configdoc.VerifyIDs refused more (MaxBackgroundImages, the same 200).
		first := len(c.changes)
		for _, im := range imgs {
			s, ok := im.(string)
			if !ok || strings.TrimSpace(s) == "" {
				// Left blank (configdoc refuses any other kind of entry): the old slideshow skipped it, so it goes on
				// without it, or, with none left, shows what's behind (below) (review 3.6c list r3, P3).
				ch := b.change(ChangeUnknownValue, "images")
				ch.Old, ch.ShowsNow = fact(im), reasonSlideGone
				c.note(ch)
				continue
			}
			if ref := c.picture(b, "images", "backgrounds", s, reasonSlideGone); ref != "" {
				out.Images = append(out.Images, ref)
			}
		}
		if len(out.Images) == 0 {
			// Every picture gone (or none there): what's behind shows, never an empty slideshow, and the
			// words of each picture removed say so.
			for i := first; i < len(c.changes); i++ {
				if c.changes[i].ShowsNow == reasonSlideGone {
					c.changes[i].ShowsNow = reasonSlideshowEmpty
				}
			}
			if len(imgs) == 0 {
				hide("type", reasonNoPictureChosen, kind)
			}
			for _, k := range bgFields[3:] {
				b.take(k) // a slideshow with no pictures shows nothing: what's behind shows (listed above)
			}
			return nil
		}
	default:
		if kind != "" {
			b.unknown("type", "", kind)
		}
		for _, k := range bgFields[3:] {
			hide(k, reasonUnknownKind, b.take(k))
		}
		hide("value", reasonUnknownKind, value)
		hide("images", reasonUnknownKind, imgs)
		return nil
	}
	// The overlay behind the tiles showed over every kind, a colour too (owner, 2026-11-30: "Allow it, with
	// sliders"); only a picture has a fit.
	if out.Kind == BackgroundColour {
		hide("fit", reasonColourNoFit, b.take("fit"))
	} else {
		out.Fit = b.choice("fit", "background_choices", "fit")
	}
	out.OverlayOpacity = b.float("overlayOpacity", "background_choices", "overlay_opacity")
	out.OverlayBlur = b.int("overlayBlur", "background_choices", "overlay_blur")
	if out.Kind == BackgroundSlideshow {
		out.Interval = b.int("interval", "background_choices", "slide_seconds")
		switch t := b.text("transition"); {
		case t == "":
		case t == "fade": // what HOPS 3.0.0's own Sample stored for crossfade
			out.Transition = "crossfade"
			ch := b.change(ChangeOldName, "transition")
			ch.Old, ch.New = t, "crossfade"
			c.note(ch)
		case slices.Contains(BackgroundTransitions, t):
			out.Transition = t
		default:
			b.unknown("transition", reasonReadCrossfade, t)
		}
		out.TransitionDuration = b.float("transitionDuration", "background_choices", "transition_seconds")
	} else {
		for _, k := range []string{"interval", "transition", "transitionDuration"} {
			hide(k, reasonNotSlideshow, b.take(k))
		}
	}
	switch {
	case out.Kind == BackgroundColour && out.Color == "":
		return nil // its colour couldn't be read (listed as dropped by colourOf): what's behind shows
	case out.Kind == BackgroundPicture && out.Picture == "":
		if value == "" {
			hide("type", reasonNoPictureChosen, kind)
		}
		return nil
	}
	return out
}

// ---- link, note and remote script tiles --------------------------------------------------------------

func (c *converter) link(x *rd) *Link {
	l := &Link{URL: x.text("url"), AwayURL: x.text(configdoc.AwayURLKey), OpenMode: x.choice("openMode", "link_tiles", "open_mode")}
	if strings.TrimSpace(l.URL) == "" {
		// Owner, 2026-11-29: "it should stay as a link with empty address, but should be identified by
		// validation/dbcheck that it is an inconsistency". Kept (NULL, the one spelling), listed, and
		// found by Check database. An address of only spaces is no address too (phase 3.9
		// b13f): its one line says so, never that the address was a value HOPS doesn't know.
		l.URL = ""
		x.c.note(x.change(ChangeNoAddress, "url"))
	}
	// Task 166: an older import's password or key, listed (never the key), kept as it was.
	// In one order (the address, then the away address), so the list reads the same every time (review S11).
	for _, a := range []struct{ field, u string }{{"url", l.URL}, {configdoc.AwayURLKey, l.AwayURL}} {
		if _, has := configdoc.StripURLSecrets(a.u); has {
			x.c.note(x.change(ChangeAddressHasKey, a.field))
		}
	}
	sc := x.sub("statusCheck", x.place)
	if sc == nil {
		return l
	}
	defer sc.done()
	switch v := sc.take("enabled"); v {
	case true:
		l.StatusCheck = true
	case nil, false:
	default:
		sc.unknown("enabled", reasonReadCheckOff, v)
	}
	sc.unused("type")             // always "http", HOPS's only kind; 3.0 and 3.1 wrote it too
	sc.fromV2Leftover("interval") // never read: the dashboard's "Check every" decides; 3.0 and 3.1 wrote it too
	rules := map[string]any{}
	for _, k := range []string{"timeoutSeconds", "mustContain", "upCodes"} {
		if v := sc.take(k); v != nil {
			rules[k] = v
		}
	}
	if !l.StatusCheck {
		for _, k := range []string{"timeoutSeconds", "mustContain", "upCodes"} {
			if v, has := rules[k]; has && !empty(v) {
				sc.hidden(k, reasonCheckOff, v)
			}
		}
		return l
	}
	// A rule HOPS couldn't use was ignored by the checker (configdoc.TileRules), so it is removed, never
	// clamped.
	if v, has := rules["timeoutSeconds"]; has {
		f, ok := configdoc.Number(v)
		if !ok || f != math.Trunc(f) || f < 1 || f > float64(configdoc.MaxTileTimeoutSeconds) {
			sc.unknown("timeoutSeconds", reasonReadGlobal, v)
		} else {
			n := int(f)
			l.TimeoutSeconds = &n
		}
	}
	if v, has := rules["mustContain"]; has {
		s, ok := v.(string)
		if !ok || (s != "" && (strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > MaxMustContain)) {
			sc.unknown("mustContain", "", v)
		} else {
			l.MustContain = s
		}
	}
	if v, has := rules["upCodes"]; has {
		s, ok := v.(string)
		parsed, err := configdoc.ParseUpCodes(s)
		if !ok || err != nil {
			sc.unknown("upCodes", "", v)
		}
		for _, r := range parsed {
			l.UpCodes = append(l.UpCodes, CodeRange{r.Lo, r.Hi})
		}
	}
	return l
}

func (c *converter) noteTile(x *rd) *Note {
	n := &Note{Shape: x.choice("shape", "note_tiles", "shape"), Pin: x.choice("pin", "note_tiles", "pin"),
		PinColor: x.colour("pinColor"), PinMetal: x.choice("pinMetal", "note_tiles", "pin_metal"),
		PinAt: x.choice("notePinAt", "note_tiles", "pin_place"), Droop: x.flag("noteDroop", false),
		Tape: x.choice("tape", "note_tiles", "tape"), Tail: x.choice("noteTail", "note_tiles", "tail"),
		Fold: x.choice("noteFold", "note_tiles", "fold")}
	// The note's shape goes with each hidden value (New), so the words can say what the note is.
	hide := func(field, reason string, v any) {
		ch := x.change(ChangeHidden, field)
		ch.Reason, ch.Old, ch.New = reason, fact(v), n.Shape
		x.c.note(ch)
	}
	drop := func(field, reason string, v *string) {
		if *v != "" {
			hide(field, reason, *v)
			*v = ""
		}
	}
	if n.Shape != "pinned" {
		drop("pin", reasonPinnedOnly, &n.Pin)
		drop("pinColor", reasonPinnedOnly, &n.PinColor)
		drop("pinMetal", reasonPinnedOnly, &n.PinMetal)
		drop("notePinAt", reasonPinnedOnly, &n.PinAt)
		if n.Droop {
			hide("noteDroop", reasonPinnedOnly, true)
			n.Droop = false
		}
	} else if n.Droop && n.PinAt != "left" && n.PinAt != "right" {
		x.hidden("noteDroop", reasonDroopCentre, true)
		n.Droop = false
	}
	if n.Shape != "taped" {
		drop("tape", reasonTapedOnly, &n.Tape)
	}
	if n.Shape != "speech" && n.Shape != "thought" {
		drop("noteTail", reasonBubbleOnly, &n.Tail)
	}
	if n.Shape != "sticky" {
		drop("noteFold", reasonStickyOnly, &n.Fold)
	}
	return n
}

func (c *converter) script(x *rd, where string) (*Script, error) {
	s := &Script{Computer: x.text("computer"), Action: x.text("action"), ShowOutput: x.flag("showOutput", true),
		WhenClicked:      x.choice("whenClicked", "script_tiles", "when_clicked"),
		StopAfterMinutes: x.int("stopAfterMinutes", "script_tiles", "stop_after_minutes"),
		SignedInOnly:     x.flag("signedInOnly", true)}
	if s.WhenClicked == "" {
		s.WhenClicked = "run" // today's default when absent; a behaviour, so always stored (decision 5)
	}
	// One with no computer is removed and listed by items, as an import removes one whose computer isn't paired here
	// (dropUnpairedScripts; owner, 2026-11-29, F6).
	return s, nil
}

// Test seam (tenet 2: nil, and doing nothing, unless a test sets it): v2CheckForTest replaces the check of HOPS's own
// conversion of HOPS 2 data, which no data makes fail, so a test can check what HOPS says when it does.
var v2CheckForTest func(old, converted configdoc.Obj) error
