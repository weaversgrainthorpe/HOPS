package converters

import (
	"bufio"
	_ "embed"
	"fmt"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/iconnames"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Font Awesome in another dashboard's file (Task 144). Homer and Dashy name Font Awesome icons by
// their CSS classes ("fas fa-rocket", "fa-brands fa-github", "fa fa-cloud"). HOPS has Font Awesome
// Free built in (fa6-solid, fa6-regular, fa6-brands), so each becomes that icon directly:
//   - fa, fas, fa-solid: solid; far, fa-regular: regular; fab, fa-brands: brands. A plain "fa fa-x"
//     is Font Awesome 4's style: solid, with its v4 names.
//   - An old name (v4 or v5) is read as its v6 name, from Font Awesome's own rename list
//     (fa_renames.tsv, written by tools/farenames).
//   - A regular icon that Font Awesome Free has only in solid ("far fa-book") uses the solid one.
//   - A name not in the shipped sets (a Pro-only icon or style, or a typo) is not brought in: the tile
//     gets the plain icon and the result names it.

//go:embed fa_renames.tsv
var faRenamesTSV string

type faRename struct{ to, style string }

var (
	faRenamesOnce sync.Once
	faRenamesV4   map[string]faRename
	faRenamesV5   map[string]faRename
)

func loadFARenames() {
	faRenamesV4, faRenamesV5 = map[string]faRename{}, map[string]faRename{}
	sc := bufio.NewScanner(strings.NewReader(faRenamesTSV))
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			continue
		}
		r := faRename{to: f[2], style: f[3]}
		if f[0] == "v4" {
			faRenamesV4[f[1]] = r
		} else {
			faRenamesV5[f[1]] = r
		}
	}
}

// faStyles are the style classes Font Awesome Free has, as HOPS's sets.
var faStyles = map[string]string{
	"fa": "solid", "fas": "solid", "fa-solid": "solid",
	"far": "regular", "fa-regular": "regular",
	"fab": "brands", "fa-brands": "brands",
}

// faProStyles are Font Awesome Pro's own styles: none of their icons is in Font Awesome Free.
var faProStyles = map[string]bool{
	"fal": true, "fa-light": true, "fat": true, "fa-thin": true, "fad": true, "fa-duotone": true,
	"fass": true, "fasr": true, "fasl": true, "fast": true, "fa-sharp": true, "fa-sharp-solid": true,
	"fa-sharp-regular": true, "fa-sharp-light": true, "fa-sharp-thin": true, "fa-sharp-duotone": true,
	"fak": true, "fa-kit": true,
}

// faModifiers are Font Awesome classes that size, turn or animate an icon: never its name.
var faModifiers = map[string]bool{
	"fa-fw": true, "fa-lg": true, "fa-xs": true, "fa-sm": true, "fa-xl": true, "fa-2xs": true, "fa-xxs": true,
	"fa-2xl": true, "fa-spin": true, "fa-pulse": true, "fa-border": true, "fa-inverse": true, "fa-li": true,
	"fa-ul": true, "fa-pull-left": true, "fa-pull-right": true, "fa-stack": true, "fa-stack-1x": true,
	"fa-stack-2x": true, "fa-flip": true, "fa-flip-horizontal": true, "fa-flip-vertical": true, "fa-flip-both": true,
	"fa-rotate-90": true, "fa-rotate-180": true, "fa-rotate-270": true, "fa-rotate-by": true, "fa-beat": true,
	"fa-beat-fade": true, "fa-bounce": true, "fa-fade": true, "fa-shake": true, "fa-spin-pulse": true,
	"fa-spin-reverse": true, "fa-width-auto": true,
	// Font Awesome 6's family class and its logical pull classes.
	"fa-classic": true, "fa-pull-start": true, "fa-pull-end": true,
}

// faStatus is how a Font Awesome reference was brought in.
type faStatus int

const (
	faNone    faStatus = iota // not a Font Awesome reference
	faOK                      // brought in as the same icon (perhaps under its v6 name)
	faSolid                   // a regular icon Font Awesome Free has only in solid: the solid one
	faUnknown                 // a Pro icon or style, or a name the shipped sets don't have
)

// isFontAwesomeRef reports whether ref is a Font Awesome class list ("fas fa-x", "fa-x").
func isFontAwesomeRef(ref string) bool {
	for _, tok := range strings.Fields(strings.ToLower(ref)) {
		if _, ok := faStyles[tok]; ok || faProStyles[tok] {
			return true
		}
		if strings.HasPrefix(tok, "fa-") {
			return true
		}
	}
	return false
}

// faKnown reports whether "fa6-<style>:<name>" is a real icon of the shipped sets.
func faKnown(style, name string) bool {
	ok, err := iconnames.Known("fa6-" + style + ":" + name)
	return err == nil && ok
}

// convertFontAwesome is the HOPS icon for a Font Awesome class list: "fa6-solid:gauge-high" and
// faOK or faSolid, or "" and faUnknown. A reference that isn't Font Awesome is faNone.
func convertFontAwesome(ref string) (string, faStatus) {
	if !isFontAwesomeRef(ref) {
		return "", faNone
	}
	faRenamesOnce.Do(loadFARenames)
	style, name, v4, pro := "", "", false, false
	for _, tok := range strings.Fields(strings.ToLower(ref)) {
		if s, ok := faStyles[tok]; ok {
			if style == "" {
				style, v4 = s, tok == "fa"
			}
			continue
		}
		if faProStyles[tok] {
			pro = true
			continue
		}
		if faModifiers[tok] || strings.HasPrefix(tok, "fa-rotate-") {
			continue
		}
		if n, ok := strings.CutPrefix(tok, "fa-"); ok && name == "" && n != "" {
			// "fa-3x" sizes, "fa-10x" too: never a name.
			if strings.HasSuffix(n, "x") && strings.Trim(strings.TrimSuffix(n, "x"), "0123456789") == "" {
				continue
			}
			name = n
		}
	}
	if pro || name == "" {
		return "", faUnknown
	}
	if style == "" {
		style = "solid" // "fa-rocket" alone: Font Awesome draws it solid
	}
	try := func(st, n string) (string, bool) {
		if faKnown(st, n) {
			return "fa6-" + st + ":" + n, true
		}
		return "", false
	}
	// "fa fa-x" is Font Awesome 4: its own v4 list decides first, as Font Awesome's v4 shim does
	// ("fa fa-calendar" drew today's calendar-days, "fa fa-github" is a brand, "fa fa-star-o" regular).
	if v4 {
		if r, ok := faRenamesV4[name]; ok {
			st := style
			if r.style != "" {
				st = r.style
			}
			if icon, ok := try(st, r.to); ok {
				return icon, faOK
			}
		}
	}
	if icon, ok := try(style, name); ok {
		return icon, faOK
	}
	// An old name: Font Awesome 4's list first for the "fa fa-x" style, its 5's list first otherwise.
	lists := []map[string]faRename{faRenamesV5, faRenamesV4}
	if v4 {
		lists = []map[string]faRename{faRenamesV4, faRenamesV5}
	}
	renamed := name
	for _, l := range lists {
		r, ok := l[name]
		if !ok {
			continue
		}
		st := style
		if r.style != "" && v4 {
			st = r.style // a v4 outline icon ("fa-file-o") is regular in v6, a v4 brand is brands
		}
		if icon, ok := try(st, r.to); ok {
			return icon, faOK
		}
		if renamed == name {
			renamed = r.to
		}
	}
	// Regular is Free for only some icons: the solid one stands in, and the result says so.
	if style == "regular" {
		for _, n := range []string{name, renamed} {
			if icon, ok := try("solid", n); ok {
				return icon, faSolid
			}
		}
	}
	return "", faUnknown
}

// iconTally collects, over one import, how each tile's and folder's icon came across, for the notes.
type iconTally struct {
	lostTiles, lostFolders []string        // icons HOPS can't draw (emoji, "favicon", a path on the old server)
	lostWhy                map[string]bool // why, for each of those (lostReason)
	// Dashboard Icons names HOPS's set lacks, `"Name" (hl-x)`, tiles' and folders' apart (review 3.6c list r15, R15-2).
	notShipped, notShippedFolders []string
	// Font Awesome Pro or unknown icons, `"Name" (fas fa-x)`, tiles' and folders' apart.
	faUnknown, faUnknownFolders []string
	faSolid                []string        // regular icons only Free in solid
}

// The reasons an icon reference can't be drawn, in the order the result names them.
const (
	whyEmoji      = "an emoji"
	whyFavicon    = "a \"favicon\" the old dashboard fetched from the site"
	whyGenerative = "a \"generative\" picture the old dashboard made up"
	whyLocal      = "an icon stored on the old dashboard's own server"
	whyUnknown    = "an icon name HOPS doesn't know"
)

var lostReasonOrder = []string{whyEmoji, whyFavicon, whyGenerative, whyLocal, whyUnknown}

// lostReason is why HOPS can't draw ref (one convertIcon refused, not a Dashboard Icons name).
func lostReason(ref string) string {
	lower := strings.ToLower(strings.TrimSpace(ref))
	switch {
	case lower == "favicon" || strings.HasPrefix(lower, "favicon-"):
		return whyFavicon
	case lower == "generative":
		return whyGenerative
	case strings.ContainsAny(lower, "./\\"):
		return whyLocal
	}
	for _, r := range lower {
		if r < 0x80 && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return whyUnknown
		}
	}
	return whyEmoji
}

// tile is the icon for a tile named name from the other dashboard's references, tried in order (Homer
// shows a logo before an icon); with none, the plain icon.
func (t *iconTally) tile(name string, refs ...string) (icon, iconURL string) {
	icon, iconURL, ok := t.resolve(name, false, refs)
	if !ok {
		return genericIcon, ""
	}
	return icon, iconURL
}

// folder is a folder's icon, as tile, but a folder with no usable icon has none.
func (t *iconTally) folder(name string, refs ...string) (icon, iconURL string) {
	icon, iconURL, _ = t.resolve(name, true, refs)
	return icon, iconURL
}

func (t *iconTally) resolve(name string, folder bool, refs []string) (string, string, bool) {
	had, unknownFA, notShipped, why := false, "", "", ""
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		had = true
		if fa, st := convertFontAwesome(ref); st != faNone {
			switch st {
			case faOK:
				return fa, "", true
			case faSolid:
				t.faSolid = append(t.faSolid, name)
				return fa, "", true
			}
			if unknownFA == "" {
				unknownFA = ref
			}
			continue
		}
		if icon, iconURL, ok := convertIcon(ref); ok {
			return icon, iconURL, true
		}
		// The first reference's reason is the one named.
		if strings.HasPrefix(strings.ToLower(ref), "hl-") {
			if notShipped == "" && why == "" {
				notShipped = ref
			}
		} else if why == "" && notShipped == "" {
			why = lostReason(ref)
		}
	}
	switch {
	case unknownFA != "" && folder:
		t.faUnknownFolders = append(t.faUnknownFolders, quotedName(name)+" ("+unknownFA+")")
	case unknownFA != "":
		t.faUnknown = append(t.faUnknown, quotedName(name)+" ("+unknownFA+")")
	case notShipped != "" && folder:
		t.notShippedFolders = append(t.notShippedFolders, quotedName(name)+" ("+notShipped+")")
	case notShipped != "":
		t.notShipped = append(t.notShipped, quotedName(name)+" ("+notShipped+")")
	case had && folder:
		t.lostFolders = append(t.lostFolders, name)
		t.lost(why)
	case had:
		t.lostTiles = append(t.lostTiles, name)
		t.lost(why)
	case !folder:
		return genericIcon, "", true // no icon in the file: the generic one, nothing lost
	}
	return "", "", false
}

func (t *iconTally) lost(why string) {
	if t.lostWhy == nil {
		t.lostWhy = map[string]bool{}
	}
	t.lostWhy[why] = true
}

// notes are the result's lines about icons: Pro or unknown Font Awesome icons, regular icons shown solid (nothing to
// do), and icons HOPS can't draw; "the icon … it" for one and "icons … them" for several, each ending with what each
// place now shows, for only the kinds there are (store.IconsNow; review 3.6c list r15, R15-1, R15-2).
func (t *iconTally) notes() []Note {
	var out []Note
	if n := len(t.faUnknown) + len(t.faUnknownFolders); n > 0 {
		what, has := "Font Awesome Pro or unknown icons for %s", "has no icons of those names"
		if n == 1 {
			what, has = "the Font Awesome Pro or unknown icon for %s", "has no icon of that name"
		}
		whats, names := tilesAndFolders(len(t.faUnknown), len(t.faUnknownFolders), noteListAsIs(t.faUnknown), noteListAsIs(t.faUnknownFolders))
		out = append(out, checkNote(fmt.Sprintf("Not brought in: "+what+": %s. Font Awesome Free (built into HOPS) %s. %s",
			whats, names, has, store.IconsNow(len(t.faUnknown), len(t.faUnknownFolders), 0, true))))
	}
	if len(t.faSolid) > 0 {
		are := counted.Words(len(t.faSolid), "icon is", "icons are")
		out = append(out, nothingNote(fmt.Sprintf("%s shown in Font Awesome's solid style, because its regular style isn't in Font Awesome Free: %s.",
			are, noteList(t.faSolid))))
	}
	if n := len(t.notShipped) + len(t.notShippedFolders); n > 0 {
		what, has := "icons for %s", "have no icons by those names"
		if n == 1 {
			what, has = "the icon for %s", "have no icon called that"
		}
		whats, names := tilesAndFolders(len(t.notShipped), len(t.notShippedFolders), noteListAsIs(t.notShipped), noteListAsIs(t.notShippedFolders))
		out = append(out, checkNote(fmt.Sprintf("Not brought in: "+what+", because HOPS's built-in icons (Dashboard Icons) %s: %s. %s",
			whats, has, names, store.IconsNow(len(t.notShipped), len(t.notShippedFolders), 0, true))))
	}
	var whys []string
	for _, w := range lostReasonOrder {
		if t.lostWhy[w] {
			whys = append(whys, w)
		}
	}
	return append(out, iconNote(t.lostTiles, t.lostFolders, whys)...)
}
