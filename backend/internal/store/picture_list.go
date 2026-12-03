package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // a GIF's size, for the list
	_ "image/jpeg" // a JPEG's size
	_ "image/png"  // a PNG's size
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	_ "golang.org/x/image/webp" // a WebP's size

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/iconsets"
)

// The one list of icons and the one list of backgrounds (owner 2026-11-29: "there is only one set of results";
// design §2.4): Settings › Icons, Settings › Backgrounds and both pickers show every built-in and every one of
// yours in ONE list, fully mixed (Sort by applies to the whole list). A row says whether it is built in (from
// `builtin_key`, nothing new stored) or, for yours, how it came in (`added_by`: Uploaded / Discovered / From an
// address). One Source list: Both (the default), Yours, All built-in, each built-in set; a set's own categories
// are a search option once that set is the Source. Built-ins come from the running HOPS (the catalogue), yours
// from the tables; nothing is copied anywhere.
//
// The list is built here and paged (Pi Zero: thousands of built-ins are never sent at once): the answer holds one
// page of rows, the counts the toolbar shows, and nothing else.

// The Sources the list may be narrowed to, besides a built-in set's own (AppSource, "mdi", …, PresetSource).
const (
	SourceBoth    = ""
	SourceYours   = "yours"
	SourceBuiltIn = "builtin"
)

// The orders the list may be in.
const (
	SortName        = "name"
	SortMostUsed    = "most-used"
	SortUnusedFirst = "unused-first"
	// SortBest is Best match (owner, R3.4 fifth-builder ruling a): the exact name or set name first, then names and
	// set names that start with what was typed (the closest first), then the rest. The icon editor's type-ahead asks
	// for it, and the one list's Sort by offers it, and starts on it, while a search is typed.
	SortBest = "best"
)

// OtherSetCategory is the set category of an icon its set doesn't categorise (owner 2026-11-29: "the rest and all
// Simple Icons in 'Other' within their set").
const OtherSetCategory = "Other"

// MaxListPage is the most rows one answer holds (the shared pager's largest rows per page).
const MaxListPage = 200

// PictureListQuery is what the toolbar asks for.
type PictureListQuery struct {
	Source      string // SourceBoth, SourceYours, SourceBuiltIn, or a built-in set's Source
	Category    string // a category's ref (a built-in key, or "yours:<id>"); "" = every category
	SetCategory string // a set category's name (Source is a set with categories); "" = all of the set
	Search      string // matches the name and the category's name, any case
	Sort        string // SortName (the default), SortMostUsed, SortUnusedFirst, SortBest
	Page, Size  int    // the page (from 1) and rows per page (at most MaxListPage)
	// At is an entry's ref (one just added or changed): the answer is the page that holds it under the filters
	// above (Page is then ignored), and its At says where it is; when the filters hide it, Page is answered as usual.
	At string
}

// ListAt answers a query's At: where that entry is.
type ListAt struct {
	Ref string `json:"ref"`
	// Found: HOPS has it (false: deleted since, never a page). Hidden: the search, Source, Category or set category
	// hides it; Category (its ref) and CategoryName then say which category it is in.
	Found        bool   `json:"found"`
	Hidden       bool   `json:"hidden,omitempty"`
	Category     string `json:"category,omitempty"`
	CategoryName string `json:"categoryName,omitempty"`
}

// PictureList is GET /api/icons's and GET /api/backgrounds's answer: one page of the one list, and the toolbar's
// counts. Its browser type is generated (cmd/twinsgen).
type PictureList struct {
	Rows []PictureRow `json:"rows"`
	// Total is how many rows match; All is how many the chosen Source has (the search's "Found n of m").
	Total int `json:"total"`
	All   int `json:"all"`
	Page  int `json:"page"`
	Size  int `json:"size"`
	// Sources: Both, Yours, All built-in, then each built-in set, with how many each has.
	Sources []ListSource `json:"sources"`
	// Categories: the category list's choices (HOPS's built-in ones, then yours), each with how many of the chosen
	// Source's rows are in it.
	Categories []ListCategory `json:"categories"`
	// SetCategories: the chosen set's own categories (when the Source is a set that has them), then Other.
	SetCategories []ListSetCategory `json:"setCategories,omitempty"`
	// Problem: a part HOPS couldn't read (the sets' own categories), in words; the rest of the list is whole.
	Problem string `json:"problem,omitempty"`
	// At: where the entry the query's At named is (absent when none was named).
	At *ListAt `json:"at,omitempty"`
	// SetOnly: how many of the chosen Source's built-ins are in none of the Category list's categories, only in their
	// set's own (choosing the set as Source lists them by those). Overlap: how many more the Category list's counts
	// hold than there are rows, as an icon can be in more than one category. So the counts add up: the Category
	// counts + SetOnly − Overlap = All (R3.4 review B13).
	SetOnly int `json:"setOnly"`
	Overlap int `json:"overlap"`
}

// ListSource is one choice of the Source list.
type ListSource struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

// ListCategory is one choice of the Category list.
type ListCategory struct {
	Ref     string `json:"ref"`
	Name    string `json:"name"`
	BuiltIn bool   `json:"builtIn"`
	// Icon is the category's own icon as a draft entry (Ref "" when none is chosen); NoIcon: No icon was chosen.
	Icon   PictureEntry `json:"icon"`
	NoIcon bool         `json:"noIcon,omitempty"`
	Count  int          `json:"count"`
}

// ListSetCategory is one of a set's own categories.
type ListSetCategory struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// PictureRow is one icon or background in the list.
type PictureRow struct {
	// Entry is the row as a dashboard's draft carries it (its icons or backgrounds list), sent as it is when the
	// row is picked: the pointer (Entry.Ref: "yours:<id>" or the built-in's key), the address HOPS serves its
	// picture at ("" for a set icon, drawn from its set by key), and the name and colour only as the admin set them.
	Entry PictureEntry `json:"entry"`
	// Name is the name shown (HOPS's own for a built-in not renamed).
	Name    string `json:"name"`
	BuiltIn bool   `json:"builtIn"`
	// Source: a built-in's Source (AppSource, a set's, PresetSource); SourceYours for yours.
	Source string `json:"source"`
	// AddedBy: how one of yours came in (AddedByUpload, AddedByAddress, AddedByDiscovery); empty on a built-in.
	AddedBy string `json:"addedBy,omitempty"`
	// Category is its category's ref ("" for a set icon in none of HOPS's categories), CategoryName its name.
	Category     string `json:"category"`
	CategoryName string `json:"categoryName"`
	// SetCategories: a set icon's own categories (Other when its set gives it none).
	SetCategories []string `json:"setCategories,omitempty"`
	// Changed: a built-in you renamed or moved (its thin row holds the change).
	Changed bool `json:"changed,omitempty"`
	// Missing: one of yours whose file has gone from HOPS's data folder (shown, never hidden). Unknown: a built-in
	// in use that this HOPS doesn't have (a later release removed it, or the data came from a newer HOPS).
	Missing bool `json:"missing,omitempty"`
	Unknown bool `json:"unknown,omitempty"`
	// Unchecked: HOPS couldn't check one of yours' file (it can't be read, for a reason other than its being gone):
	// neither fine nor missing (R3.4 review S3). SizeUnread: its picture's size in pixels couldn't be read (it may be
	// damaged); never said of an SVG or a video, which have none to read.
	Unchecked  bool `json:"unchecked,omitempty"`
	SizeUnread bool `json:"sizeUnread,omitempty"`
	// Uses is how many places use it (the details are GET …/usage).
	Uses int `json:"uses"`
	// Yours and a built-in background: the picture's size in pixels (0 when it can't be told, such as an SVG) and
	// its file's size.
	Width  int   `json:"width,omitempty"`
	Height int   `json:"height,omitempty"`
	Bytes  int64 `json:"bytes,omitempty"`
}

// A listRow is a row of the list's table (one of yours, or a built-in's thin row), or a built-in the catalogue
// doesn't offer (an alias or hidden icon in use, or one this HOPS doesn't have).
type listRow struct {
	id               int64 // the table's row (0: none)
	ref, name, lower string
	lowerRef         string // a built-in's key, lower case (the search and Best match find it)
	builtIn          bool
	source           string
	addedBy          string
	category         string   // ref; for a thin row, the category it was moved to ("" = HOPS's own)
	cats             []string // every category it is in (for a built-in not in the catalogue: HOPS's)
	setCats          []string
	address          string
	unknown          bool
	ownName, colour  string // the name and colour the admin set (yours' name; a built-in's thin row's)
	uses             int
	sha, media       string // yours
	bytes            int64
}

// catalogueEntry is one built-in, as the list keeps it for the life of HOPS (read once from the binary).
type catalogueEntry struct {
	key, name, lower, lowerKey, source, address string
	cats                                        []string // HOPS's categories it is in (a pick may be in two); the first is shown
	setCats                                     []string
	width, height                               int   // a built-in background's, from its embedded file
	bytes                                       int64 // the same
}

// listCounts are the counts one Source's rows give the toolbar.
type listCounts struct {
	all     int
	perCat  map[string]int // by category ref (each row in each of its categories)
	perSet  map[string]int // by set category name
	setOnly int            // built-ins in none of HOPS's categories (found by their set's own categories)
	overlap int            // how many more the category counts hold than there are rows (a row in two categories)
}

func newListCounts() *listCounts {
	return &listCounts{perCat: map[string]int{}, perSet: map[string]int{}}
}

func (c *listCounts) clone() *listCounts {
	out := &listCounts{all: c.all, setOnly: c.setOnly, overlap: c.overlap, perCat: make(map[string]int, len(c.perCat)),
		perSet: make(map[string]int, len(c.perSet))}
	for k, v := range c.perCat {
		out.perCat[k] = v
	}
	for k, v := range c.perSet {
		out.perSet[k] = v
	}
	return out
}

// add counts one row (sign 1) or takes it away again (sign -1).
func (c *listCounts) add(cats, setCats []string, builtIn bool, sign int) {
	c.all += sign
	for _, k := range cats {
		c.perCat[k] += sign
	}
	if len(cats) > 1 {
		c.overlap += sign * (len(cats) - 1)
	}
	if len(cats) == 0 && builtIn {
		c.setOnly += sign
	}
	for _, s := range setCats {
		c.perSet[s] += sign
	}
}

// catalogue is a list's built-ins, built once for the life of HOPS (R3.4 review S5: never copied per request), with
// the counts each Source's built-ins give, worked out once.
type catalogue struct {
	entries []catalogueEntry
	byKey   map[string]int
	sources []string               // the built-in Sources, in the order the Source list shows them
	counts  map[string]*listCounts // by Source (SourceBuiltIn: every built-in)
	problem string                 // a part couldn't be read (a set, the sets' own categories), in words
}

type catalogueOnce struct {
	once sync.Once
	c    *catalogue
}

var (
	iconCatalogue       catalogueOnce
	backgroundCatalogue catalogueOnce
)

// setCategoriesProblem is said when the sets' own categories can't be read (R2: never "in no category").
const setCategoriesProblem = "HOPS couldn't read the categories of the Material Design and Font Awesome icons that come " +
	"with it, so they can't be listed by those categories. Every icon still works. The details are in Settings › Logs"

// setsUnreadProblem names the built-in sets HOPS couldn't read (R3.4 review S7): the rest of the list is whole.
func setsUnreadProblem(labels []string) string {
	return "HOPS couldn't read these icons that come with it, so they aren't listed: " + strings.Join(labels, ", ") +
		". Everything else is listed. The details are in Settings › Logs"
}

// finish works out what the catalogue keeps besides its entries: the index by key and the counts.
func (c *catalogue) finish() {
	c.byKey = make(map[string]int, len(c.entries))
	c.counts = map[string]*listCounts{SourceBuiltIn: newListCounts()}
	for _, s := range c.sources {
		c.counts[s] = newListCounts()
	}
	for i := range c.entries {
		e := &c.entries[i]
		e.lower, e.lowerKey = strings.ToLower(e.name), strings.ToLower(e.key)
		c.byKey[e.key] = i
		c.counts[SourceBuiltIn].add(e.cats, e.setCats, true, 1)
		if c.counts[e.source] == nil {
			c.counts[e.source] = newListCounts()
		}
		c.counts[e.source].add(e.cats, e.setCats, true, 1)
	}
}

// buildIconCatalogue reads every built-in icon the lists offer: the app icons, then each set's names that
// visible gives (iconsets.Visible). A set that can't be read is left out and named in the problem (S7).
func buildIconCatalogue(visible func(prefix string) ([]string, error)) *catalogue {
	c := &catalogue{}
	var unread []string
	if entries, err := fs.ReadDir(assets.DashboardIcons, "dashboard-icons"); err != nil {
		slog.Error("couldn't read the app icons HOPS packages", "component", "pictures", "err", err)
		unread = append(unread, sourceLabel(AppSource))
	} else {
		apps, err := readAppIcons(entries)
		if err != nil {
			slog.Error("couldn't read the app icons HOPS packages", "component", "pictures", "err", err)
			unread = append(unread, sourceLabel(AppSource))
		} else {
			c.entries = append(c.entries, apps...)
		}
	}
	c.sources = append(c.sources, AppSource)
	catsBad := false
	for _, prefix := range iconsets.Prefixes {
		src := iconsets.SourceOf(prefix)
		if c.sources[len(c.sources)-1] != src {
			c.sources = append(c.sources, src)
		}
		set, setCatsBad, err := readIconSet(prefix, src, visible)
		catsBad = catsBad || setCatsBad
		if err != nil {
			slog.Error("couldn't read a built-in icon set", "component", "pictures", "set", prefix, "err", err)
			unread = append(unread, iconsets.Label(prefix))
			continue
		}
		c.entries = append(c.entries, set...)
	}
	var problems []string
	if len(unread) > 0 {
		problems = append(problems, setsUnreadProblem(unread))
	}
	if catsBad {
		problems = append(problems, setCategoriesProblem)
	}
	c.problem = strings.Join(problems, ". ")
	c.finish()
	return c
}

// readAppIcons is the app icons' entries, from the packaged files.
func readAppIcons(entries []fs.DirEntry) ([]catalogueEntry, error) {
	var apps []catalogueEntry
	for _, e := range entries {
		file, ok := strings.CutSuffix(e.Name(), ".svg")
		if e.IsDir() || !ok {
			continue
		}
		b, known, err := BuiltInIcon(appPrefix + file)
		if err != nil {
			return nil, err
		}
		if known {
			apps = append(apps, catalogueEntry{key: b.Key, name: b.Name, source: AppSource, cats: b.Categories, address: b.Address})
		}
	}
	return apps, nil
}

// readIconSet is one set's entries; catsBad: its own categories couldn't be read (each is listed in none).
func readIconSet(prefix, src string, visible func(prefix string) ([]string, error)) ([]catalogueEntry, bool, error) {
	names, err := visible(prefix)
	if err != nil {
		return nil, false, err
	}
	catsBad := false
	set := make([]catalogueEntry, 0, len(names))
	for _, n := range names {
		key := prefix + ":" + n
		b, _, err := BuiltInIcon(key)
		if err != nil {
			return nil, false, err
		}
		cats, cerr := iconsets.CategoriesOf(key)
		if cerr != nil {
			catsBad = true
		}
		if len(cats) == 0 && cerr == nil {
			cats = []string{OtherSetCategory}
		}
		set = append(set, catalogueEntry{key: key, name: b.Name, source: src, cats: b.Categories, setCats: cats})
	}
	return set, catsBad, nil
}

func buildBackgroundCatalogue() *catalogue {
	c := &catalogue{sources: []string{PresetSource}}
	unread := 0
	for _, k := range BuiltInBackgroundKeys() {
		b, _ := BuiltInBackground(k)
		e := catalogueEntry{key: k, name: b.Name, source: PresetSource, cats: b.Categories, address: b.Address}
		// Its sizes, from the embedded file (R3.4 fifth-builder ruling): read once for the life of HOPS, only the
		// picture's header, so the Pi Zero isn't asked to decode 96 pictures.
		var ok bool
		e.width, e.height, e.bytes, ok = presetSize(path.Base(b.Address))
		if !ok {
			unread++
		}
		c.entries = append(c.entries, e)
	}
	if unread > 0 {
		c.problem = fmt.Sprintf("HOPS couldn't read the size of %d of its built-in backgrounds, so their previews don't say it. "+
			"Every background still works", unread)
	}
	c.finish()
	return c
}

// presetSize is a built-in background's pixel size and file size, read from its embedded file; ok is false when the
// file can't be found or read (a broken build), and then nothing is said rather than a size of 0.
func presetSize(file string) (width, height int, bytes int64, ok bool) {
	stored, found := assets.PresetFile(file)
	if !found {
		return 0, 0, 0, false
	}
	fi, err := fs.Stat(assets.Presets, stored)
	if err != nil {
		return 0, 0, 0, false
	}
	f, err := assets.Presets.Open(stored)
	if err != nil {
		return 0, 0, 0, false
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0, 0, false
	}
	return cfg.Width, cfg.Height, fi.Size(), true
}

// sourceLabel names a Source in the list.
func sourceLabel(src string) string {
	switch src {
	case SourceBoth:
		return "Both"
	case SourceYours:
		return "Yours"
	case SourceBuiltIn:
		return "All built-in"
	case AppSource:
		return "Dashboard Icons"
	case PresetSource:
		return "Built-in"
	case "font-awesome":
		return "Font Awesome"
	}
	return iconsets.Label(src)
}

func iconCatalogueRead() *catalogue {
	iconCatalogue.once.Do(func() { iconCatalogue.c = buildIconCatalogue(iconsets.Visible) })
	return iconCatalogue.c
}

func backgroundCatalogueRead() *catalogue {
	backgroundCatalogue.once.Do(func() { backgroundCatalogue.c = buildBackgroundCatalogue() })
	return backgroundCatalogue.c
}

// ListIcons is one page of the one list of icons.
func (p *Pictures) ListIcons(ctx context.Context, db *sql.DB, q PictureListQuery) (*PictureList, error) {
	return p.list(ctx, db, iconList, iconCatalogueRead(), q)
}

// ListBackgrounds is one page of the one list of backgrounds.
func (p *Pictures) ListBackgrounds(ctx context.Context, db *sql.DB, q PictureListQuery) (*PictureList, error) {
	return p.list(ctx, db, backgroundList, backgroundCatalogueRead(), q)
}

// ListCategories is the Category list of table (icons or backgrounds) with its counts over Both, as Manage
// categories shows it: no rows are matched, sorted or paged for it (S5).
func (p *Pictures) ListCategories(ctx context.Context, db *sql.DB, table string) ([]ListCategory, error) {
	l, cat := iconList, iconCatalogueRead
	if table == "backgrounds" {
		l, cat = backgroundList, backgroundCatalogueRead
	}
	out, err := p.listing(ctx, db, l, cat(), PictureListQuery{}, true)
	if err != nil {
		return nil, err
	}
	return out.Categories, nil
}

// listRefused is a query the list can't answer (a Source or order it doesn't have): HOPS's page never sends one.
func listRefused(detail string) *Refused {
	return &Refused{What: "couldn't show the list: the page asked for something HOPS doesn't have. Reload the page", Technical: detail}
}

// lv is one row while the list is worked out, without copying the catalogue: a built-in the catalogue offers (e, with
// t its thin row if it has one), or a row of the table or a built-in the catalogue doesn't offer (t alone).
type lv struct {
	e *catalogueEntry
	t *listRow
}

func (v lv) ref() string {
	if v.e != nil {
		return v.e.key
	}
	return v.t.ref
}

func (v lv) builtIn() bool { return v.e != nil || v.t.builtIn }

func (v lv) source() string {
	if v.e != nil {
		return v.e.source
	}
	return v.t.source
}

// name and lower: a built-in renamed by its thin row shows that name.
func (v lv) name() string {
	if v.t != nil && v.t.name != "" {
		return v.t.name
	}
	return v.e.name
}

func (v lv) lower() string {
	if v.t != nil && v.t.name != "" {
		return v.t.lower
	}
	return v.e.lower
}

func (v lv) lowerRef() string {
	if v.e != nil {
		return v.e.lowerKey
	}
	return v.t.lowerRef
}

// cats are the categories it is in: the one a thin row moved it to, else its own.
func (v lv) cats() []string {
	if v.t != nil && v.t.category != "" {
		return []string{v.t.category}
	}
	if v.e != nil {
		return v.e.cats
	}
	return v.t.cats
}

func (v lv) category() string {
	if c := v.cats(); len(c) > 0 {
		return c[0]
	}
	return ""
}

func (v lv) setCats() []string {
	if v.e != nil {
		return v.e.setCats
	}
	return v.t.setCats
}

func (v lv) uses() int {
	if v.t != nil {
		return v.t.uses
	}
	return 0
}

func (v lv) changed() bool {
	return v.e != nil && v.t != nil && (v.t.name != "" || v.t.colour != "" || v.t.category != "")
}

func inSource(source string, v lv) bool {
	switch source {
	case SourceBoth:
		return true
	case SourceYours:
		return !v.builtIn()
	case SourceBuiltIn:
		return v.builtIn()
	}
	return v.builtIn() && v.source() == source
}

// bestRank is how well a row matches what was typed (SortBest): 0 for the exact name or set name, 1 + how much is
// left over for a name or set name that starts with it (so "mdi:ser" puts mdi:server before mdi:serial-port), and
// past every start for the rest.
func bestRank(v lv, needle string) int {
	const rest = 1 << 20
	if needle == "" {
		return rest
	}
	ref := ""
	if v.builtIn() {
		ref = v.lowerRef()
	}
	best := rest
	for _, s := range []string{v.lower(), ref} {
		switch {
		case s == "":
		case s == needle:
			return 0
		case strings.HasPrefix(s, needle):
			best = min(best, 1+len(s)-len(needle))
		}
	}
	return best
}

func (p *Pictures) list(ctx context.Context, db *sql.DB, l pictureList, cat *catalogue, q PictureListQuery) (*PictureList, error) {
	return p.listing(ctx, db, l, cat, q, false)
}

// listing answers q; countsOnly answers only the toolbar's counts (no rows).
func (p *Pictures) listing(ctx context.Context, db *sql.DB, l pictureList, cat *catalogue, q PictureListQuery, countsOnly bool) (*PictureList, error) {
	switch q.Sort {
	case "":
		q.Sort = SortName
	case SortName, SortMostUsed, SortUnusedFirst, SortBest:
	default:
		return nil, listRefused("sort " + trunc(q.Sort))
	}
	known := q.Source == SourceBoth || q.Source == SourceYours || q.Source == SourceBuiltIn
	for _, s := range cat.sources {
		known = known || q.Source == s
	}
	if !known {
		return nil, listRefused("source " + trunc(q.Source))
	}
	if q.Size <= 0 {
		q.Size = 50
	}
	q.Size = min(q.Size, MaxListPage)
	q.Page = max(q.Page, 1)

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, failure(picturesCheckFailed, "starting to read the list", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep

	cats, err := listCategories(ctx, tx, l.categories)
	if err != nil {
		return nil, failure(picturesCheckFailed, "reading the categories", err)
	}
	uses, err := useCounts(ctx, tx, l.table)
	if err != nil {
		return nil, failure(picturesCheckFailed, "counting where each is used", err)
	}
	rows, err := tableRows(ctx, tx, l, cats, uses)
	if err != nil {
		return nil, failure(picturesCheckFailed, "reading the "+l.table, err)
	}

	// The table's rows: a thin row lies over its catalogue entry; yours, and a built-in the catalogue doesn't offer
	// (known to HOPS through the one function Check database asks, or unknown), are rows of their own.
	thin := map[int]*listRow{}
	var others []lv
	for i := range rows {
		r := &rows[i]
		if !r.builtIn {
			others = append(others, lv{t: r})
			continue
		}
		if at, ok := cat.byKey[r.ref]; ok {
			thin[at] = r
			continue
		}
		b, known, err := builtInPicture(l.table, r.ref)
		if err != nil {
			return nil, failure(picturesCheckFailed, "reading HOPS's built-in "+l.table, err)
		}
		r.lowerRef = strings.ToLower(r.ref)
		if !known { // a built-in in use that this HOPS doesn't have: shown, never dropped
			r.unknown = true
			if r.category != "" {
				r.cats = []string{r.category}
			}
		} else {
			r.source, r.address, r.cats = b.Source, b.Address, b.Categories
			if r.category != "" {
				r.cats = []string{r.category}
			}
			if l.table == "icons" && b.Source != AppSource {
				if sc, cerr := iconsets.CategoriesOf(r.ref); cerr == nil {
					if len(sc) == 0 {
						sc = []string{OtherSetCategory}
					}
					r.setCats = sc
				}
			}
			if r.name == "" {
				r.name = b.Name
			}
		}
		if r.name == "" {
			r.name = r.ref
		}
		r.lower = strings.ToLower(r.name)
		others = append(others, lv{t: r})
	}

	out := &PictureList{Page: q.Page, Size: q.Size, Problem: cat.problem}
	// The Source list's counts: the catalogue's, then the table's rows of their own.
	yours := 0
	extra := map[string]int{}
	for _, v := range others {
		if v.builtIn() {
			extra[SourceBuiltIn]++
			extra[v.source()]++
		} else {
			yours++
		}
	}
	builtIns := len(cat.entries) + extra[SourceBuiltIn]
	out.Sources = append(out.Sources, ListSource{Key: SourceBoth, Label: sourceLabel(SourceBoth), Count: builtIns + yours},
		ListSource{Key: SourceYours, Label: sourceLabel(SourceYours), Count: yours},
		ListSource{Key: SourceBuiltIn, Label: sourceLabel(SourceBuiltIn), Count: builtIns})
	if len(cat.sources) > 1 { // one built-in set (the backgrounds) is All built-in itself
		for _, s := range cat.sources {
			out.Sources = append(out.Sources, ListSource{Key: s, Label: sourceLabel(s), Count: cat.counts[s].all + extra[s]})
		}
	}

	// The chosen Source's counts: the catalogue's, worked out once, with what the table's rows change.
	var counts *listCounts
	switch q.Source {
	case SourceYours:
		counts = newListCounts()
	case SourceBoth:
		counts = cat.counts[SourceBuiltIn].clone()
	default:
		counts = cat.counts[q.Source].clone()
	}
	for at, t := range thin {
		e := &cat.entries[at]
		if t.category != "" && inSource(q.Source, lv{e: e}) {
			counts.add(e.cats, e.setCats, true, -1)
			counts.add([]string{t.category}, e.setCats, true, 1)
		}
	}
	for _, v := range others {
		if inSource(q.Source, v) {
			counts.add(v.cats(), v.setCats(), v.builtIn(), 1)
		}
	}
	out.All, out.SetOnly, out.Overlap = counts.all, counts.setOnly, counts.overlap

	// The Category list: HOPS's built-in categories, then yours, each counted in the chosen Source.
	for _, c := range cats.ordered {
		icon := []PictureEntry{c.icon}
		if err := FillBuiltInAddresses(icon, nil); err != nil {
			return nil, failure(picturesCheckFailed, "reading HOPS's built-in icons", err)
		}
		out.Categories = append(out.Categories, ListCategory{Ref: c.ref, Name: c.name, BuiltIn: c.builtIn, Icon: icon[0],
			NoIcon: c.noIcon, Count: counts.perCat[c.ref]})
	}
	// The chosen set's own categories.
	setNames, err := iconsets.CategoryNames(q.Source)
	if err == nil && len(setNames) > 0 {
		for _, n := range append(setNames, OtherSetCategory) {
			out.SetCategories = append(out.SetCategories, ListSetCategory{Name: n, Count: counts.perSet[n]})
		}
	}
	if countsOnly {
		return out, nil
	}

	// The search, the category and the set category, then the order. The search matches where an entry is used
	// too (controller ruling 2, 2026-12-03): read only when there is a search, and only for the entries in use.
	needle := strings.ToLower(strings.TrimSpace(q.Search))
	var usedText map[int64]string
	if needle != "" && len(uses) > 0 {
		if usedText, err = placesText(ctx, tx, l.table); err != nil {
			return nil, failure(picturesCheckFailed, "reading where each is used, for the search", err)
		}
	}
	catLower := make(map[string]string, len(cats.byRef))
	for ref, c := range cats.byRef {
		catLower[ref] = strings.ToLower(c.name)
	}
	matches := func(v lv) bool {
		if !inSource(q.Source, v) {
			return false
		}
		if q.Category != "" && !slices.Contains(v.cats(), q.Category) {
			return false
		}
		if q.SetCategory != "" && !containsFold(v.setCats(), q.SetCategory) {
			return false
		}
		if needle == "" || strings.Contains(v.lower(), needle) {
			return true
		}
		for _, c := range v.cats() {
			if strings.Contains(catLower[c], needle) {
				return true
			}
		}
		// A built-in is found by its set name too ("mdi:server"), as the icon editor tells the admin to type it.
		if v.builtIn() && strings.Contains(v.lowerRef(), needle) {
			return true
		}
		return v.t != nil && v.t.id != 0 && strings.Contains(usedText[v.t.id], needle)
	}
	var match []lv
	for i := range cat.entries {
		v := lv{e: &cat.entries[i], t: thin[i]}
		if matches(v) {
			match = append(match, v)
		}
	}
	for _, v := range others {
		if matches(v) {
			match = append(match, v)
		}
	}
	var rank map[*catalogueEntry]int
	var rankOther map[*listRow]int
	if q.Sort == SortBest {
		rank, rankOther = map[*catalogueEntry]int{}, map[*listRow]int{}
		for _, v := range match {
			if r := bestRank(v, needle); v.e != nil {
				rank[v.e] = r
			} else {
				rankOther[v.t] = r
			}
		}
	}
	rankOf := func(v lv) int {
		if v.e != nil {
			return rank[v.e]
		}
		return rankOther[v.t]
	}
	slices.SortStableFunc(match, func(a, b lv) int {
		switch q.Sort {
		case SortBest:
			if c := rankOf(a) - rankOf(b); c != 0 {
				return c
			}
		case SortMostUsed:
			if c := b.uses() - a.uses(); c != 0 {
				return c
			}
		case SortUnusedFirst:
			if au, bu := a.uses() == 0, b.uses() == 0; au != bu {
				if au {
					return -1
				}
				return 1
			}
		}
		if c := strings.Compare(a.lower(), b.lower()); c != 0 {
			return c
		}
		return strings.Compare(a.ref(), b.ref())
	})
	out.Total = len(match)
	if q.At != "" {
		out.At = &ListAt{Ref: q.At}
		if i := slices.IndexFunc(match, func(v lv) bool { return v.ref() == q.At }); i >= 0 {
			out.At.Found = true
			q.Page = i/q.Size + 1
			out.Page = q.Page
		} else if v, ok := findRow(cat, thin, others, q.At); ok {
			out.At.Found, out.At.Hidden = true, true
			out.At.Category, out.At.CategoryName = v.category(), cats.name(v.category())
		}
	}
	from := min((q.Page-1)*q.Size, len(match))
	to := min(from+q.Size, len(match))
	out.Rows = make([]PictureRow, 0, to-from)
	for _, v := range match[from:to] {
		out.Rows = append(out.Rows, p.pictureRow(v, cats))
	}
	return out, nil
}

// findRow is the row with ref, wherever it is.
func findRow(cat *catalogue, thin map[int]*listRow, others []lv, ref string) (lv, bool) {
	if at, ok := cat.byKey[ref]; ok {
		return lv{e: &cat.entries[at], t: thin[at]}, true
	}
	for _, v := range others {
		if v.ref() == ref {
			return v, true
		}
	}
	return lv{}, false
}

// pictureRow is a row as the page gets it.
func (p *Pictures) pictureRow(v lv, cats *listCats) PictureRow {
	row := PictureRow{Name: v.name(), BuiltIn: v.builtIn(), Source: v.source(), Category: v.category(),
		CategoryName: cats.name(v.category()), SetCategories: v.setCats(), Changed: v.changed(), Uses: v.uses()}
	row.Entry.Ref = v.ref()
	if v.e != nil {
		row.Entry.Address, row.Bytes, row.Width, row.Height = v.e.address, v.e.bytes, v.e.width, v.e.height
	}
	if t := v.t; t != nil {
		row.Entry.Name, row.Entry.Colour = t.ownName, t.colour
		if v.e == nil {
			row.Entry.Address, row.Unknown, row.AddedBy, row.Bytes = t.address, t.unknown, t.addedBy, t.bytes
		}
	}
	if !row.BuiltIn {
		row.Source = SourceYours
		p.fileFacts(&row, v.t)
	}
	return row
}

// placesText is, for each used row of table, the words of every place it is used (the place's name, its dashboard's
// name and address, its tab and its folders), lower case, for the search.
func placesText(ctx context.Context, q querier, table string) (map[int64]string, error) {
	byID, err := placesOf(ctx, q, table)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]string, len(byID))
	for id, ps := range byID {
		var b strings.Builder
		for _, p := range ps {
			for _, w := range append([]string{p.Name, p.Dashboard, p.DashboardPath, p.Tab}, p.Folders...) {
				b.WriteString(strings.ToLower(w))
				b.WriteString("\x00")
			}
		}
		out[id] = b.String()
	}
	return out, nil
}

func containsFold(list []string, v string) bool {
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return true
		}
	}
	return false
}

// fileFacts says what HOPS can tell of one of yours' file: gone (Missing), couldn't be checked (Unchecked), and
// its size in pixels, or that it couldn't be read (SizeUnread). What couldn't be checked goes to the log, once a file.
func (p *Pictures) fileFacts(row *PictureRow, t *listRow) {
	path := p.path(t.sha, t.media)
	_, err := p.ops.stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		row.Missing = true
		return
	case err != nil:
		row.Unchecked = true
		logOnce(path, "couldn't check a picture's file", err)
		return
	}
	if t.media == "image/svg+xml" || strings.HasPrefix(t.media, "video/") {
		return
	}
	w, h, err := pictureSize(path)
	if err != nil {
		row.SizeUnread = true
		logOnce(path, "couldn't read a picture's size", err)
		return
	}
	row.Width, row.Height = w, h
}

var logged sync.Map // a picture file's path → logged once already

func logOnce(path, what string, err error) {
	if _, done := logged.LoadOrStore(path+"\x00"+what, true); !done {
		slog.Warn(what, "component", "pictures", "file", filepath.Base(path), "err", err)
	}
}

// pictureSize is a raster picture file's size in pixels.
func pictureSize(path string) (int, int, error) {
	f, err := os.Open(path) // #nosec G304 -- a path the store made from a fingerprint
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	c, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0, err
	}
	return c.Width, c.Height, nil
}

// listCats is a category list's categories, by row id and by ref.
type listCats struct {
	byID    map[int64]listCat
	byRef   map[string]listCat
	ordered []listCat // HOPS's built-in ones in HOPS's order, then yours in your order
}

type listCat struct {
	ref, name string
	builtIn   bool
	icon      PictureEntry
	noIcon    bool
}

func (c *listCats) name(ref string) string { return c.byRef[ref].name }

// listCategories reads the category list's rows (yours, and built-ins' thin rows).
func listCategories(ctx context.Context, q querier, list string) (*listCats, error) {
	out := &listCats{byID: map[int64]listCat{}, byRef: map[string]listCat{}}
	for _, b := range BuiltInCategories(list) {
		c := listCat{ref: b.Key, name: b.Name, builtIn: true, icon: PictureEntry{Ref: b.Icon}}
		out.byRef[c.ref] = c
		out.ordered = append(out.ordered, c)
	}
	rows, err := q.QueryContext(ctx, `SELECT c.id, c.builtin_key, c.name, c.icon_choice, i.id, i.builtin_key, i.name, i.colour,
  f.sha256, f.media_type
FROM `+list+` c LEFT JOIN icons i ON i.id = c.icon_id LEFT JOIN picture_files f ON f.sha256 = i.picture_sha256
ORDER BY c.position, c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var iconID sql.NullInt64
		var key, name, choice, iconKey, iconName, colour, sha, media sql.NullString
		if err := rows.Scan(&id, &key, &name, &choice, &iconID, &iconKey, &iconName, &colour, &sha, &media); err != nil {
			return nil, err
		}
		if key.Valid {
			c, ok := out.byRef[key.String]
			if !ok { // a built-in category this HOPS doesn't have: named by its key (Check database lists it)
				c = listCat{ref: key.String, name: key.String, builtIn: true}
				out.byRef[c.ref] = c
				out.ordered = append(out.ordered, c)
			}
			out.byID[id] = c
			continue
		}
		c := listCat{ref: YoursRef(id), name: name.String, noIcon: choice.String == "none"}
		if iconID.Valid {
			c.icon = PictureEntry{Ref: pictureRef(iconKey, iconID.Int64), Name: iconName.String, Colour: colour.String}
			if sha.Valid {
				c.icon.Address = picturesAddress(sha.String, media.String)
			}
		}
		out.byID[id], out.byRef[c.ref] = c, c
		out.ordered = append(out.ordered, c)
	}
	return out, rows.Err()
}

// useCounts is how many places use each row of table (icons or backgrounds), by row id: every column that points
// at it (read from the schema), each place once.
func useCounts(ctx context.Context, q querier, table string) (map[int64]int, error) {
	refs, err := referencesTo(table + "(id)")
	if err != nil {
		return nil, err
	}
	out := map[int64]int{}
	for _, r := range refs {
		query := `SELECT ` + r.column + `, count(*) FROM ` + r.table + ` WHERE ` + r.column + ` IS NOT NULL GROUP BY ` + r.column
		if r.table == "slideshow_pictures" { // one slideshow is one place, however often it shows the picture
			query = `SELECT picture_id, count(DISTINCT choice_id) FROM slideshow_pictures GROUP BY picture_id`
		}
		rows, err := q.QueryContext(ctx, query)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var n int
			if err := rows.Scan(&id, &n); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] += n
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// tableRows reads every row of the list's table: yours whole, a built-in's thin row with only what it changes.
func tableRows(ctx context.Context, q querier, l pictureList, cats *listCats, uses map[int64]int) ([]listRow, error) {
	colour := "NULL"
	if l.table == "icons" {
		colour = "t.colour"
	}
	query := `SELECT t.id, t.builtin_key, t.name, ` + colour + `, t.category_id, t.added_by, f.sha256, f.media_type, f.bytes FROM ` + l.table + ` t
LEFT JOIN picture_files f ON f.sha256 = t.picture_sha256`
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []listRow
	for rows.Next() {
		var id int64
		var key, name, colour, addedBy, sha, media sql.NullString
		var cat, bytes sql.NullInt64
		if err := rows.Scan(&id, &key, &name, &colour, &cat, &addedBy, &sha, &media, &bytes); err != nil {
			return nil, err
		}
		r := listRow{id: id, name: name.String, ownName: name.String, colour: colour.String, lower: strings.ToLower(name.String), uses: uses[id], addedBy: addedBy.String, sha: sha.String, media: media.String, bytes: bytes.Int64}
		if cat.Valid {
			r.category = cats.byID[cat.Int64].ref
		}
		if key.Valid {
			r.ref, r.builtIn = key.String, true
			if strings.HasPrefix(r.ref, appPrefix) {
				r.source = AppSource
			} else if strings.HasPrefix(r.ref, presetPrefix) {
				r.source = PresetSource
			} else if prefix, _, ok := strings.Cut(r.ref, ":"); ok {
				r.source = iconsets.SourceOf(prefix)
			}
		} else {
			r.ref, r.source = YoursRef(id), SourceYours
			if r.sha != "" {
				r.address = picturesAddress(r.sha, r.media)
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
