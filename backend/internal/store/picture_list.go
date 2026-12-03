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
	"os"
	"path"
	"slices"
	"sort"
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
	// Uses is how many places use it (the details are GET …/usage).
	Uses int `json:"uses"`
	// Yours and a built-in background: the picture's size in pixels (0 when it can't be told, such as an SVG) and
	// its file's size.
	Width  int   `json:"width,omitempty"`
	Height int   `json:"height,omitempty"`
	Bytes  int64 `json:"bytes,omitempty"`
}

// A listRow row before paging: the built-in's catalogue entry or the row of yours, and what the tables add.
type listRow struct {
	id               int64 // the table's row (0: a built-in with no thin row)
	ref, name, lower string
	builtIn          bool
	source           string
	addedBy          string
	category         string // ref
	setCats          []string
	address          string
	changed, unknown bool
	ownName, colour  string // the name and colour the admin set (yours' name; a built-in's thin row's)
	uses             int
	sha, media       string // yours
	bytes            int64
	width, height    int // a built-in background's (yours' are read from the file as the page is answered)
	rank             int // SortBest's: 0 exact, then closer starts, then the rest
}

// bestRank is how well a row matches what was typed (SortBest): 0 for the exact name or set name, 1 + how much is
// left over for a name or set name that starts with it (so "mdi:ser" puts mdi:server before mdi:serial-port), and
// past every start for the rest.
func bestRank(r *listRow, needle string) int {
	const rest = 1 << 20
	if needle == "" {
		return rest
	}
	ref := ""
	if r.builtIn {
		ref = strings.ToLower(r.ref)
	}
	best := rest
	for _, s := range []string{r.lower, ref} {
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

// catalogueEntry is one built-in, as the list keeps it for the life of HOPS (read once from the binary).
type catalogueEntry struct {
	key, name, lower, source, category, address string
	setCats                                     []string
	width, height                               int   // a built-in background's, from its embedded file
	bytes                                       int64 // the same
}

type catalogue struct {
	once    sync.Once
	entries []catalogueEntry
	sources []string // the built-in Sources, in the order the Source list shows them
	err     error    // the catalogue itself couldn't be read (a broken build)
	problem string   // a part couldn't be read (the sets' own categories), in words
}

var (
	iconCatalogue       catalogue
	backgroundCatalogue catalogue
)

// setCategoriesProblem is said when the sets' own categories can't be read (R2: never "in no category").
const setCategoriesProblem = "HOPS couldn't read the categories of the Material Design and Font Awesome icons that come " +
	"with it, so they can't be listed by those categories. Every icon still works. The details are in Settings › Logs"

func loadIconCatalogue() {
	c := &iconCatalogue
	entries, err := fs.ReadDir(assets.DashboardIcons, "dashboard-icons")
	if err != nil {
		c.err = fmt.Errorf("reading the app icons HOPS packages: %w", err)
		return
	}
	for _, e := range entries {
		file, ok := strings.CutSuffix(e.Name(), ".svg")
		if e.IsDir() || !ok {
			continue
		}
		b, known, err := BuiltInIcon(appPrefix + file)
		if err != nil {
			c.err = err
			return
		}
		if known {
			c.entries = append(c.entries, catalogueEntry{key: b.Key, name: b.Name, source: AppSource, category: b.Category, address: b.Address})
		}
	}
	c.sources = append(c.sources, AppSource)
	catsBad := false
	for _, prefix := range iconsets.Prefixes {
		names, err := iconsets.Visible(prefix)
		if err != nil {
			c.err = fmt.Errorf("reading the %s icons: %w", prefix, err)
			return
		}
		src := iconsets.SourceOf(prefix)
		if len(c.sources) == 0 || c.sources[len(c.sources)-1] != src {
			c.sources = append(c.sources, src)
		}
		for _, n := range names {
			key := prefix + ":" + n
			b, _, err := BuiltInIcon(key)
			if err != nil {
				c.err = err
				return
			}
			cats, cerr := iconsets.CategoriesOf(key)
			if cerr != nil {
				catsBad = true
			}
			if len(cats) == 0 && cerr == nil {
				cats = []string{OtherSetCategory}
			}
			c.entries = append(c.entries, catalogueEntry{key: key, name: b.Name, source: src, category: b.Category, setCats: cats})
		}
	}
	if catsBad {
		c.problem = setCategoriesProblem
	}
	for i := range c.entries {
		c.entries[i].lower = strings.ToLower(c.entries[i].name)
	}
}

func loadBackgroundCatalogue() {
	c := &backgroundCatalogue
	unread := 0
	for _, k := range BuiltInBackgroundKeys() {
		b, _ := BuiltInBackground(k)
		e := catalogueEntry{key: k, name: b.Name, lower: strings.ToLower(b.Name), source: PresetSource,
			category: b.Category, address: b.Address}
		// Its sizes, from the embedded file (R3.4 fifth-builder ruling): read once for the life of HOPS, only the
		// picture's header, so the Pi Zero isn't asked to decode 96 pictures.
		var ok bool
		e.width, e.height, e.bytes, ok = presetSize(path.Base(b.Address))
		if !ok {
			unread++
		}
		c.entries = append(c.entries, e)
	}
	c.sources = []string{PresetSource}
	if unread > 0 {
		c.problem = fmt.Sprintf("HOPS couldn't read the size of %d of its built-in backgrounds, so their previews don't say it. "+
			"Every background still works", unread)
	}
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

// ListIcons is one page of the one list of icons.
func (p *Pictures) ListIcons(ctx context.Context, db *sql.DB, q PictureListQuery) (*PictureList, error) {
	iconCatalogue.once.Do(loadIconCatalogue)
	return p.list(ctx, db, iconList, &iconCatalogue, q)
}

// ListBackgrounds is one page of the one list of backgrounds.
func (p *Pictures) ListBackgrounds(ctx context.Context, db *sql.DB, q PictureListQuery) (*PictureList, error) {
	backgroundCatalogue.once.Do(loadBackgroundCatalogue)
	return p.list(ctx, db, backgroundList, &backgroundCatalogue, q)
}

// listRefused is a query the list can't answer (a Source or order it doesn't have): HOPS's page never sends one.
func listRefused(detail string) *Refused {
	return &Refused{What: "couldn't show the list: the page asked for something HOPS doesn't have. Reload the page", Technical: detail}
}

func (p *Pictures) list(ctx context.Context, db *sql.DB, l pictureList, cat *catalogue, q PictureListQuery) (*PictureList, error) {
	if cat.err != nil {
		return nil, failure(picturesCheckFailed, "reading HOPS's built-in "+l.table, cat.err)
	}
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

	// Every built-in, with what its thin row changes; then the thin rows of built-ins this HOPS doesn't have.
	all := make([]listRow, 0, len(cat.entries)+len(rows))
	thin := map[string]*listRow{}
	for i := range rows {
		if rows[i].builtIn {
			thin[rows[i].ref] = &rows[i]
		} else {
			all = append(all, rows[i])
		}
	}
	for _, e := range cat.entries {
		r := listRow{ref: e.key, name: e.name, lower: e.lower, builtIn: true, source: e.source, category: e.category,
			setCats: e.setCats, address: e.address, width: e.width, height: e.height, bytes: e.bytes}
		if t, ok := thin[e.key]; ok {
			r.id, r.uses = t.id, t.uses
			if t.name != "" {
				r.name, r.lower, r.changed = t.name, strings.ToLower(t.name), true
			}
			if t.colour != "" {
				r.changed = true
			}
			r.ownName, r.colour = t.ownName, t.colour
			if t.category != "" {
				r.category, r.changed = t.category, true
			}
			delete(thin, e.key)
		}
		all = append(all, r)
	}
	for _, t := range thin { // a built-in in use that this HOPS doesn't have: shown, never dropped
		r := *t
		r.unknown = true
		if r.name == "" {
			r.name, r.lower = r.ref, strings.ToLower(r.ref)
		}
		all = append(all, r)
	}

	out := &PictureList{Page: q.Page, Size: q.Size, Problem: cat.problem}
	// The Source list's counts, then the chosen Source's rows.
	counts := map[string]int{}
	for _, r := range all {
		if r.builtIn {
			counts[SourceBuiltIn]++
			counts[r.source]++
		} else {
			counts[SourceYours]++
		}
	}
	out.Sources = append(out.Sources, ListSource{Key: SourceBoth, Label: sourceLabel(SourceBoth), Count: len(all)},
		ListSource{Key: SourceYours, Label: sourceLabel(SourceYours), Count: counts[SourceYours]},
		ListSource{Key: SourceBuiltIn, Label: sourceLabel(SourceBuiltIn), Count: counts[SourceBuiltIn]})
	if len(cat.sources) > 1 { // one built-in set (the backgrounds) is All built-in itself
		for _, s := range cat.sources {
			out.Sources = append(out.Sources, ListSource{Key: s, Label: sourceLabel(s), Count: counts[s]})
		}
	}
	inSource := all[:0:0]
	for _, r := range all {
		switch {
		case q.Source == SourceBoth,
			q.Source == SourceYours && !r.builtIn,
			q.Source == SourceBuiltIn && r.builtIn,
			r.builtIn && r.source == q.Source:
			inSource = append(inSource, r)
		}
	}
	out.All = len(inSource)

	// The Category list: HOPS's built-in categories, then yours, each counted in the chosen Source.
	perCat := map[string]int{}
	for _, r := range inSource {
		perCat[r.category]++
	}
	for _, c := range cats.ordered {
		icon := []PictureEntry{c.icon}
		if err := FillBuiltInAddresses(icon, nil); err != nil {
			return nil, failure(picturesCheckFailed, "reading HOPS's built-in icons", err)
		}
		out.Categories = append(out.Categories, ListCategory{Ref: c.ref, Name: c.name, BuiltIn: c.builtIn, Icon: icon[0],
			NoIcon: c.noIcon, Count: perCat[c.ref]})
	}
	// The chosen set's own categories.
	setNames, err := iconsets.CategoryNames(q.Source)
	if err == nil && len(setNames) > 0 {
		perSet := map[string]int{}
		for _, r := range inSource {
			for _, c := range r.setCats {
				perSet[c]++
			}
		}
		for _, n := range append(setNames, OtherSetCategory) {
			out.SetCategories = append(out.SetCategories, ListSetCategory{Name: n, Count: perSet[n]})
		}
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
	match := inSource[:0:0]
	for _, r := range inSource {
		if q.Category != "" && r.category != q.Category {
			continue
		}
		if q.SetCategory != "" && !containsFold(r.setCats, q.SetCategory) {
			continue
		}
		// A built-in is found by its set name too ("mdi:server"), as the icon editor tells the admin to type it.
		if needle != "" && !strings.Contains(r.lower, needle) && !strings.Contains(strings.ToLower(cats.name(r.category)), needle) &&
			(!r.builtIn || !strings.Contains(strings.ToLower(r.ref), needle)) &&
			(r.id == 0 || !strings.Contains(usedText[r.id], needle)) {
			continue
		}
		match = append(match, r)
	}
	if q.Sort == SortBest {
		for i := range match {
			match[i].rank = bestRank(&match[i], needle)
		}
	}
	sort.SliceStable(match, func(i, j int) bool {
		a, b := &match[i], &match[j]
		switch q.Sort {
		case SortBest:
			if a.rank != b.rank {
				return a.rank < b.rank
			}
		case SortMostUsed:
			if a.uses != b.uses {
				return a.uses > b.uses
			}
		case SortUnusedFirst:
			if (a.uses == 0) != (b.uses == 0) {
				return a.uses == 0
			}
		}
		if a.lower != b.lower {
			return a.lower < b.lower
		}
		return a.ref < b.ref
	})
	out.Total = len(match)
	if q.At != "" {
		out.At = &ListAt{Ref: q.At}
		if i := slices.IndexFunc(match, func(r listRow) bool { return r.ref == q.At }); i >= 0 {
			out.At.Found = true
			q.Page = i/q.Size + 1
			out.Page = q.Page
		} else if i := slices.IndexFunc(all, func(r listRow) bool { return r.ref == q.At }); i >= 0 {
			out.At.Found, out.At.Hidden = true, true
			out.At.Category, out.At.CategoryName = all[i].category, cats.name(all[i].category)
		}
	}
	from := min((q.Page-1)*q.Size, len(match))
	to := min(from+q.Size, len(match))
	out.Rows = make([]PictureRow, 0, to-from)
	for _, r := range match[from:to] {
		row := PictureRow{Entry: PictureEntry{Ref: r.ref, Name: r.ownName, Colour: r.colour, Address: r.address},
			Name: r.name, BuiltIn: r.builtIn, Source: r.source, AddedBy: r.addedBy,
			Category: r.category, CategoryName: cats.name(r.category), SetCategories: r.setCats,
			Changed: r.changed, Unknown: r.unknown, Uses: r.uses, Bytes: r.bytes, Width: r.width, Height: r.height}
		if !r.builtIn {
			row.Source = SourceYours
			path := p.path(r.sha, r.media)
			if _, err := p.ops.stat(path); errors.Is(err, os.ErrNotExist) {
				row.Missing = true
			} else if err == nil {
				row.Width, row.Height = pictureSize(path)
			}
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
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

// pictureSize is a picture file's size in pixels, or 0, 0 when it can't be told (an SVG, a video).
func pictureSize(path string) (int, int) {
	f, err := os.Open(path) // #nosec G304 -- a path the store made from a fingerprint
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	c, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0
	}
	return c.Width, c.Height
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
