package database

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The 3.2 sample dashboards (owner, 2026-11-20): a fresh install starts with them, and the first
// start of 3.2 on data that already has a config adds them ONCE, beside what is there. This one-time
// add is the single allowed exception to "no v3→v3 migration code": it only adds dashboards; it
// never changes or removes one.
//
// It is remembered in once_markers (the table signout.go uses for its one-time 3.2 step): the row
// sampleAddedMarker is written, in the same transaction as the dashboards and the notice, when they
// are added, and a fresh install writes it when it seeds them. While the row is there nothing is
// added again, so a sample the admin deleted never comes back. If adding fails nothing is written
// (no row either), the caller shows the reason, and the next start tries again.
const sampleAddedMarker = "sample-3.2-added"

// SampleAddedNoticeID is the armed_notices id of the one-time notice that says the sample was added.
const SampleAddedNoticeID = "sample-3-2-added"

// AddedDashboard is one dashboard the Sample's add put in, as its words name it: Name as stored, Usual the name it
// ships with (Name differs when the usual name or address was taken), AdminOnly whether only the signed-in admin sees it.
type AddedDashboard struct {
	Name, Usual string
	AdminOnly   bool
}

// SampleAddedWords is the one sentence that says which dashboards the Sample's add put in (owner, 2026-12-09: "talk
// about them in the same sentence rather than as 2 independent things"; Admin tools described truly), without its
// lead ("HOPS added …" is the caller's) and without a full stop: "2 dashboards: "Sample 3.2", a tour of what HOPS 3.2
// can do, and "Admin tools 3.2", which only you see when signed in. To change or delete them: Settings › Dashboards.
// Nothing else to do". A dashboard whose usual name or address was taken is named as added, and why. when (a moment in
// brackets, or "") goes after the count, or after a single dashboard's name.
func SampleAddedWords(added []AddedDashboard, when string) string {
	var each, usual, now []string
	for _, a := range added {
		what := "a tour of what HOPS 3.2 can do"
		if a.AdminOnly {
			what = "which only you see when signed in"
		}
		name := fmt.Sprintf("%q", a.Name)
		if len(added) == 1 {
			name += when
		}
		each = append(each, name+", "+what)
		if a.Usual != "" && a.Usual != a.Name {
			usual, now = append(usual, fmt.Sprintf("%q", a.Usual)), append(now, fmt.Sprintf("%q", a.Name))
		}
	}
	it := "them"
	w := fmt.Sprintf("%d dashboards%s: ", len(added), when)
	switch len(added) {
	case 0: // a notice whose list was lost: still said, never `0 dashboards: .`
		w = "its Sample dashboards" + when
	case 1:
		it, w = "it", "the dashboard "
	}
	w += joinAnd(each, ", and ") + ". "
	switch len(usual) {
	case 0:
	case 1:
		w += "You already had a dashboard called " + usual[0] + " or at its address, so the new one is " + now[0] + ". "
	default:
		w += "You already had dashboards called " + joinAnd(usual, " and ") + " or at their addresses, so the new ones are " +
			joinAnd(now, " and ") + ". "
	}
	return w + "To change or delete " + it + ": Settings › Dashboards. Nothing else to do"
}

// joinAnd is "a", "a<last>b", "a, b<last>c".
func joinAnd(parts []string, last string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + last + parts[len(parts)-1]
}

// sampleAddedText is the old storage's notice that the Sample was added: the same sentence as the new storage's.
func sampleAddedText(added []AddedDashboard) string {
	return "HOPS added " + SampleAddedWords(added, "") + "."
}

// SampleAdd is what AddSampleOnce did.
type SampleAdd struct {
	// Added is true when this start added the sample dashboards.
	Added bool
	// Names are the added dashboards' names, as stored (e.g. "Sample 3.2", or "Sample 3.2 (2)" when you already had
	// a dashboard of that name or at its address).
	Names []string
}

// AddSampleOnce adds the sample dashboards to the stored config once (see sampleAddedMarker). Run it
// at start, after the stored config is in this build's form. Nothing is done when it was done
// before. An error means nothing was written: the caller shows it, and the next start tries again.
func AddSampleOnce(db *sql.DB) (SampleAdd, error) {
	return addOrSettled(db, func() (SampleAdd, error) { return addSampleOnceTx(db) })
}

// addOrSettled runs try. If it fails but the marker is there now, another HOPS start on the same
// data (two at once: the loser's write fails as busy) added the sample meanwhile: that is not a
// failure, so nothing is reported (never a false warning). Otherwise its error stands.
func addOrSettled(db *sql.DB, try func() (SampleAdd, error)) (SampleAdd, error) {
	res, err := try()
	if err == nil {
		return res, nil
	}
	var state string
	if db.QueryRow("SELECT state FROM once_markers WHERE name = ?", sampleAddedMarker).Scan(&state) == nil {
		return SampleAdd{}, nil
	}
	return SampleAdd{}, err
}

func addSampleOnceTx(db *sql.DB) (SampleAdd, error) {
	tx, err := db.Begin()
	if err != nil {
		return SampleAdd{}, fmt.Errorf("couldn't start: %w", err)
	}
	defer tx.Rollback() // #nosec G104 -- no-op after Commit; on an error path the primary error is returned
	var state string
	switch err := tx.QueryRow("SELECT state FROM once_markers WHERE name = ?", sampleAddedMarker).Scan(&state); {
	case err == nil:
		return SampleAdd{}, nil // added before (or a fresh install): never again
	case !errors.Is(err, sql.ErrNoRows):
		return SampleAdd{}, fmt.Errorf("couldn't read whether it was added before: %w", err)
	}
	doc, err := configdoc.Load(tx)
	if err != nil {
		return SampleAdd{}, fmt.Errorf("couldn't read your dashboards: %w", err)
	}
	had, _ := doc["dashboards"].([]any)
	before := len(had)
	names, err := AddSampleDashboards(doc)
	if err != nil {
		return SampleAdd{}, err
	}
	sample, err := SampleDoc()
	if err != nil {
		return SampleAdd{}, err
	}
	all, _ := doc["dashboards"].([]any)
	shipped, _ := sample["dashboards"].([]any)
	var added []AddedDashboard
	for i, x := range all[before:] { // addSampleDashboards appended them in the Sample's order
		d, _ := x.(configdoc.Obj)
		var usual string
		if i < len(shipped) {
			s, _ := shipped[i].(configdoc.Obj)
			usual, _ = s["name"].(string)
		}
		admin, _ := d["adminOnly"].(bool)
		added = append(added, AddedDashboard{Name: names[i], Usual: usual, AdminOnly: admin})
	}
	if err := configdoc.Save(tx, doc); err != nil {
		return SampleAdd{}, fmt.Errorf("couldn't save the dashboards: %w", err)
	}
	if _, err := tx.Exec("INSERT OR REPLACE INTO once_markers (name, state, updated_at) VALUES (?, 'done', "+hopstime.SQLNow+")", sampleAddedMarker); err != nil {
		return SampleAdd{}, fmt.Errorf("couldn't record that it was added: %w", err)
	}
	if _, err := tx.Exec("INSERT OR REPLACE INTO armed_notices (id, text) VALUES (?, ?)", SampleAddedNoticeID, sampleAddedText(added)); err != nil {
		return SampleAdd{}, fmt.Errorf("couldn't save its notice: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return SampleAdd{}, fmt.Errorf("couldn't save the dashboards: %w", err)
	}
	return SampleAdd{Added: true, Names: names}, nil
}

// markSampleAdded records, in a fresh install's seeding or a factory reset, that the sample is there.
func markSampleAdded(e configdoc.Execer) error {
	_, err := e.Exec("INSERT OR REPLACE INTO once_markers (name, state, updated_at) VALUES (?, 'done', "+hopstime.SQLNow+")", sampleAddedMarker)
	return err
}

// AddSampleDashboards appends the built-in sample's dashboards to doc as the one-time add does
// (addSampleDashboards) and returns their names. Nothing is saved.
func AddSampleDashboards(doc configdoc.Obj) ([]string, error) {
	sample, err := SampleDoc()
	if err != nil {
		return nil, err
	}
	return addSampleDashboards(doc, sample)
}

// addSampleDashboards appends a copy of every dashboard of sample to doc, after its own, and
// returns their names. Nothing in doc is changed but its dashboards list growing; the names, addresses and
// ids are placed by PlaceSample (the one rule, which the new storage's one-time add uses too), and their
// revisions are raised past doc's highest.
//
// The result is verified as a save is (ids unique across the document, each dashboard well-formed).
func addSampleDashboards(doc, sample configdoc.Obj) ([]string, error) {
	have, _ := doc["dashboards"].([]any)
	taken := NewSampleTaken()
	for _, x := range have {
		d, _ := x.(configdoc.Obj)
		n, _ := d["name"].(string)
		p, _ := d["path"].(string)
		taken.AddDashboard(n, p)
		if o, ok := d["order"].(float64); ok && o > taken.Order {
			taken.Order = o
		}
	}
	collectIDs(configdoc.Obj{"dashboards": have}, taken.IDs)
	floor := configdoc.HighestRevision(doc)
	added, out, err := PlaceSample(sample, taken)
	if err != nil {
		return nil, err
	}
	configdoc.RaiseRevisions(configdoc.Obj{"dashboards": added}, floor)
	doc["dashboards"] = append(have, added...)
	if err := configdoc.VerifyIDs(doc); err != nil {
		return nil, fmt.Errorf("the dashboards would not fit: %w", err)
	}
	for _, x := range added {
		if err := configdoc.VerifyDashboard(x.(configdoc.Obj)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SampleTaken is what the data already has that the sample's dashboards must not repeat: names (any case),
// addresses, ids (dashboards', tabs' and items', one set) and the highest dashboard order.
type SampleTaken struct {
	names, paths map[string]bool
	IDs          map[string]bool
	Order        float64
}

// NewSampleTaken is an empty SampleTaken (Order -1: the sample's first dashboard is order 0).
func NewSampleTaken() *SampleTaken {
	return &SampleTaken{names: map[string]bool{}, paths: map[string]bool{}, IDs: map[string]bool{}, Order: -1}
}

// AddDashboard records a dashboard's name and address as taken.
func (t *SampleTaken) AddDashboard(name, path string) {
	t.names[strings.ToLower(strings.TrimSpace(name))] = true
	t.paths[pathKey(path)] = true
}

// Taken reports whether name (any case) and path are already taken in t.
func (t *SampleTaken) Taken(name, path string) (nameTaken, pathTaken bool) {
	return t.names[strings.ToLower(strings.TrimSpace(name))], t.paths[pathKey(path)]
}

// Place is the name and address a dashboard called name at path takes beside what t holds, and records them as
// taken (the one clash rule, which PlaceSample and the store's import both use): a name or address already used (any
// case), or an address HOPS's own pages use (configdoc.HOPSPageOf), takes the next free pair, "<name> (2)" and "<path>-2", then "<name> (3)" and "<path>-3", and so on.
// When the address is under one of HOPS's own pages, the number goes on its first part ("/admin/x" -> "/admin-2/x"):
// on the end it would still be under that page (phase 3.9 b12w, as the old import did).
func (t *SampleTaken) Place(name, path string) (string, string, error) {
	n, p, err := t.Free(name, path)
	if err != nil {
		return "", "", err
	}
	t.AddDashboard(n, p)
	return n, p, nil
}

// Free is the pair Place gives name and path, without recording it as taken (Save as a new dashboard tries a shorter
// name with it when the numbered one is longer than a dashboard's name may be).
func (t *SampleTaken) Free(name, path string) (string, string, error) {
	return t.free(name, path, false)
}

// FreeNumbered is Free's pair for name and path when they must take a number ("<name> (2)" and "<path>-2" at least)
// even if name itself is free: the import's clash rule asks it with a shortened name (store.NameFitting), so the
// shortened name still carries the number its address took.
func (t *SampleTaken) FreeNumbered(name, path string) (string, string, error) {
	return t.free(name, path, true)
}

func (t *SampleTaken) free(name, path string, numbered bool) (string, string, error) {
	n, p, i := name, path, 2
	if numbered {
		n, p, i = fmt.Sprintf("%s (%d)", name, i), numberedPath(path, i), i+1
	}
	for ; t.names[strings.ToLower(strings.TrimSpace(n))] || t.paths[pathKey(p)] || configdoc.HOPSPageOf(p) != ""; i++ {
		if i > 50 {
			return "", "", fmt.Errorf("every name like %q is taken", name)
		}
		n, p = fmt.Sprintf("%s (%d)", name, i), numberedPath(path, i)
	}
	return n, p, nil
}

// PlaceSample places every dashboard of sample beside what taken holds (changing sample's dashboards in place)
// and returns them, with their names (the one rule for the 3.2 sample's one-time add, owner 2026-11-20):
//   - a name or address already used (any case) takes the next free one: "<name> (2)" and "<path>-2" (then
//     "<name> (3)" and "<path>-3", and so on); the shipped names already carry "3.2" (owner, 2026-12-09: always
//     "Sample 3.2" and "Admin tools 3.2");
//   - ids already used get a "-2" (then "-3" ...) on every id of that dashboard;
//   - their order follows taken's highest.
func PlaceSample(sample configdoc.Obj, taken *SampleTaken) ([]any, []string, error) {
	ids := taken.IDs
	var added []any
	var out []string
	for _, x := range sample["dashboards"].([]any) {
		d, ok := x.(configdoc.Obj)
		if !ok {
			return nil, nil, errors.New("the built-in sample has a dashboard that is not an object")
		}
		base, _ := d["name"].(string)
		bp, _ := d["path"].(string)
		name, path, err := taken.Place(base, bp)
		if err != nil {
			return nil, nil, err
		}
		d["name"], d["path"] = name, path
		own := map[string]bool{}
		collectIDs(configdoc.Obj{"dashboards": []any{d}}, own)
		suffix := ""
		for i := 2; clashes(own, ids, suffix); i++ {
			if i > 50 {
				return nil, nil, fmt.Errorf("the ids of the dashboard %q are all taken", name)
			}
			suffix = fmt.Sprintf("-%d", i)
		}
		if suffix != "" {
			reID(d, suffix)
		}
		collectIDs(configdoc.Obj{"dashboards": []any{d}}, ids)
		taken.Order++
		d["order"] = taken.Order
		added = append(added, d)
		out = append(out, name)
	}
	return added, out, nil
}

// numberedPath is path with -i on its end, or on its first part when that is one of HOPS's own pages.
func numberedPath(path string, i int) string {
	if configdoc.HOPSPageOf(path) == "" {
		return fmt.Sprintf("%s-%d", path, i)
	}
	lead := len(path) - len(strings.TrimLeft(path, "/"))
	seg, rest, more := strings.Cut(path[lead:], "/")
	out := path[:lead] + fmt.Sprintf("%s-%d", seg, i)
	if more {
		out += "/" + rest
	}
	return out
}

func pathKey(p string) string {
	return strings.ToLower("/" + strings.TrimLeft(strings.TrimSpace(p), "/"))
}

// collectIDs adds every dashboard, tab, tile and folder id of doc to ids.
func collectIDs(doc configdoc.Obj, ids map[string]bool) {
	eachIDHolder(doc, func(o configdoc.Obj) {
		if id, ok := o["id"].(string); ok {
			ids[id] = true
		}
	})
}

func clashes(own, taken map[string]bool, suffix string) bool {
	for id := range own {
		if taken[id+suffix] {
			return true
		}
	}
	return false
}

func reID(d configdoc.Obj, suffix string) {
	eachIDHolder(configdoc.Obj{"dashboards": []any{d}}, func(o configdoc.Obj) {
		if id, ok := o["id"].(string); ok {
			o["id"] = id + suffix
		}
	})
}

// eachIDHolder calls fn on every dashboard, tab and item (at any depth) of doc.
func eachIDHolder(doc configdoc.Obj, fn func(configdoc.Obj)) {
	var items func(c configdoc.Obj)
	items = func(c configdoc.Obj) {
		kids, _ := c["children"].([]any)
		for _, k := range kids {
			n, ok := k.(configdoc.Obj)
			if !ok {
				continue
			}
			fn(n)
			if content, ok := n["content"].(configdoc.Obj); ok {
				items(content)
			}
		}
	}
	ds, _ := doc["dashboards"].([]any)
	for _, x := range ds {
		d, ok := x.(configdoc.Obj)
		if !ok {
			continue
		}
		fn(d)
		tabs, _ := d["tabs"].([]any)
		for _, t := range tabs {
			tm, ok := t.(configdoc.Obj)
			if !ok {
				continue
			}
			fn(tm)
			if root, ok := tm["root"].(configdoc.Obj); ok {
				items(root)
			}
		}
	}
}
