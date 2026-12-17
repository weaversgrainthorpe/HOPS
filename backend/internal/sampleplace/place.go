// Package sampleplace holds the one rule that places the Sample's dashboards beside the ones already there (SampleTaken,
// PlaceSample: the next free name and address, ids that never clash), which import's clash rule, Save as a new
// dashboard, Duplicate and Discovery's new dashboard use too, and the
// one sentence that says which Sample dashboards were added (SampleAddedWords). A leaf but for configdoc: the store
// and the api use it. The Sample itself (sample.json, SampleDoc) is here too, in sample.go; the sample-no-private
// guard reads it and its two address tests here.
package sampleplace

import (
	"errors"
	"fmt"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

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

// SampleTaken is what the data already has that the sample's dashboards must not repeat: names (any case),
// addresses (exactly, letter case included), ids (dashboards', tabs' and items', one set) and the highest dashboard order.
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

// Taken reports whether name (any case) and path (exactly) are already taken in t.
func (t *SampleTaken) Taken(name, path string) (nameTaken, pathTaken bool) {
	return t.names[strings.ToLower(strings.TrimSpace(name))], t.paths[pathKey(path)]
}

// place is the name and address a dashboard called name at path takes beside what t holds, and records them as
// taken (the one clash rule, which PlaceSample and the store's import both use): a name already used (any case), an
// address already used (exactly, letter case included, as released 3.1.0 and the save's clash check compare it), or an
// address HOPS's own pages use (configdoc.HOPSPageOf), takes the next free pair, "<name> (2)" and "<path>-2", then "<name> (3)" and "<path>-3", and so on.
// When the address is under one of HOPS's own pages, the number goes on its first part ("/admin/x" -> "/admin-2/x"):
// on the end it would still be under that page (phase 3.9 b12w, as the old import did).
func (t *SampleTaken) place(name, path string) (string, string, error) {
	n, p, err := t.Free(name, path)
	if err != nil {
		return "", "", err
	}
	t.AddDashboard(n, p)
	return n, p, nil
}

// Free is the pair place gives name and path, without recording it as taken (Save as a new dashboard tries a shorter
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
	for ; t.names[strings.ToLower(strings.TrimSpace(n))] || t.addressTaken(p); i++ {
		if i > 50 {
			return "", "", fmt.Errorf("every name like %q is taken", name)
		}
		n, p = fmt.Sprintf("%s (%d)", name, i), numberedPath(path, i)
	}
	return n, p, nil
}

// LastAddressNumber is the last number FreeAddress tries: past NumberedAddress(path, LastAddressNumber), every address
// like path is taken, and the refusal says the two ends.
const LastAddressNumber = 50

// NumberedAddress is path with number i, as FreeAddress numbers it ("/lab-2"; a HOPS page's "/settings-2/x").
func NumberedAddress(path string, i int) string { return numberedPath(path, i) }

// FreeAddress is the address alone by the same rule, for a dashboard whose name is its own business (Duplicate's copy
// name, Discovery's new dashboard): path itself when it is free, else "<path>-2", "<path>-3", and so on (as released
// 3.1.0 numbered it). It doesn't record it as taken.
func (t *SampleTaken) FreeAddress(path string) (string, error) {
	p := path
	for i := 2; t.addressTaken(p); i++ {
		if i > LastAddressNumber {
			return "", fmt.Errorf("every address like %q is taken", path)
		}
		p = numberedPath(path, i)
	}
	return p, nil
}

// addressTaken: a dashboard already has address p (exactly, letter case included), or it is one of HOPS's own pages
// (HOPSPageOf, in any case).
func (t *SampleTaken) addressTaken(p string) bool {
	return t.paths[pathKey(p)] || configdoc.HOPSPageOf(p) != ""
}

// PlaceSample places every dashboard of sample beside what taken holds (changing sample's dashboards in place)
// and returns them, with their names (the one rule for the 3.2 sample's one-time add, owner 2026-11-20):
//   - a name already used (any case) or an address already used (exactly) takes the next free one: "<name> (2)" and "<path>-2" (then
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
		name, path, err := taken.place(base, bp)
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

// pathKey is the form an address is compared in: with one leading "/", its letter case kept (as the database's
// UNIQUE address and the save's clash check compare it).
func pathKey(p string) string {
	return "/" + strings.TrimLeft(strings.TrimSpace(p), "/")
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
