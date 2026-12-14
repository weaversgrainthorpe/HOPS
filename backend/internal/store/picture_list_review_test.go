package store

import (
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/iconsets"
)

// S1 (R3.4 review): an alias or hidden icon a tile uses is KNOWN: listed by its icon's name, in its set's counts (an
// unknown "mdi:" key is counted under Material Design too, by its prefix);
// only a key the catalogue truly lacks is Unknown, and the list and Check database agree (one function).
func TestListKnowsAHiddenOrAliasIcon(t *testing.T) {
	ctx := context.Background()
	db, p, _, _ := usedSetup(t)
	const hidden = "mdi:1-2-3"
	visible, err := iconsets.Visible("mdi")
	if err != nil {
		t.Fatal(err)
	}
	if b, ok, err := BuiltInIcon(hidden); err != nil || !ok || slices.Contains(visible, "1-2-3") {
		t.Fatalf("the test needs a name HOPS knows but doesn't offer: %+v %v %v", b, ok, err)
	}
	before, err := p.ListIcons(ctx, db, PictureListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO icons (builtin_key, added_at) VALUES (?, 1), ('mdi:zz-gone-from-hops', 1)`, hidden); err != nil {
		t.Fatal(err)
	}
	l, err := p.ListIcons(ctx, db, PictureListQuery{Search: hidden})
	if err != nil {
		t.Fatal(err)
	}
	r := rowNamed(t, l, hidden)
	if r.Unknown || r.Name == hidden || r.Source != "mdi" || !r.BuiltIn {
		t.Fatalf("a hidden icon HOPS has: %+v", r)
	}
	count := func(l *PictureList, key string) int {
		for _, s := range l.Sources {
			if s.Key == key {
				return s.Count
			}
		}
		return -1
	}
	if count(l, "mdi") != count(before, "mdi")+2 || count(l, SourceBuiltIn) != count(before, SourceBuiltIn)+2 {
		t.Fatalf("source counts: mdi %d→%d, built-in %d→%d", count(before, "mdi"), count(l, "mdi"),
			count(before, SourceBuiltIn), count(l, SourceBuiltIn))
	}
	gone, _ := p.ListIcons(ctx, db, PictureListQuery{Search: "zz-gone"})
	if len(gone.Rows) != 1 || !gone.Rows[0].Unknown {
		t.Fatalf("a key HOPS lacks: %+v", gone.Rows)
	}
	c, err := p.Check(ctx, db, false)
	if err != nil {
		t.Fatal(err)
	}
	var unknown []string
	for _, u := range c.UnknownKeys {
		if u.Table == "icons" {
			unknown = append(unknown, u.Key)
		}
	}
	if !slices.Equal(unknown, []string{"mdi:zz-gone-from-hops"}) {
		t.Fatalf("Check database's unknown icons %v; want only the one the list marks", unknown)
	}
}

// S7: one built-in set that can't be read doesn't empty the list: the rest (yours included) is listed and the set
// is named in Problem.
func TestListWithADamagedSet(t *testing.T) {
	ctx := context.Background()
	db, p, icon, _ := usedSetup(t)
	cat := buildIconCatalogue(func(prefix string) ([]string, error) {
		if prefix == "simple-icons" {
			return nil, errors.New("damaged pack")
		}
		return iconsets.Visible(prefix)
	})
	l, err := p.list(ctx, db, iconList, cat, PictureListQuery{Size: MaxListPage})
	if err != nil {
		t.Fatalf("the list failed as a whole: %v", err)
	}
	if !strings.Contains(l.Problem, "Simple Icons") {
		t.Fatalf("problem %q doesn't name the set", l.Problem)
	}
	yours, err := p.list(ctx, db, iconList, cat, PictureListQuery{Source: SourceYours})
	if err != nil || len(yours.Rows) != 1 || yours.Rows[0].Entry.Ref != icon.Ref {
		t.Fatalf("yours: %v %+v", err, yours)
	}
	mdi, err := p.list(ctx, db, iconList, cat, PictureListQuery{Source: "mdi", Size: 1})
	if err != nil || mdi.All < 5000 {
		t.Fatalf("mdi: %v %+v", err, mdi)
	}
	si, err := p.list(ctx, db, iconList, cat, PictureListQuery{Source: "simple-icons"})
	if err != nil || si.All != 0 {
		t.Fatalf("the damaged set: %v %+v", err, si)
	}
}

// S8: a HOPS pick in two categories is listed under both: the Category filter matches any of an entry's
// categories, and each category's count holds it.
func TestListAPickInTwoCategories(t *testing.T) {
	ctx := context.Background()
	db, p, _, _ := usedSetup(t)
	for _, cat := range []string{"databases", "storage"} {
		l, err := p.ListIcons(ctx, db, PictureListQuery{Category: cat, Size: MaxListPage})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(refsOf(l.Rows), "mdi:database") {
			t.Errorf("mdi:database isn't listed under %s: %v", cat, refsOf(l.Rows))
		}
		for _, c := range l.Categories {
			if c.Ref == cat && c.Count != l.Total {
				t.Errorf("%s counts %d; the filter finds %d", cat, c.Count, l.Total)
			}
		}
	}
}

// S5: the built-in list is built once; a type-ahead request filters and sorts it without copying every row. Measured
// (bytes allocated by one request) and said in the log; the bound fails the 21 MB the review measured.
func TestListAllocationsPerTypeAhead(t *testing.T) {
	ctx := context.Background()
	db, p, _, _ := usedSetup(t)
	ask := func(q PictureListQuery) uint64 {
		if _, err := p.ListIcons(ctx, db, q); err != nil { // warm: the catalogue and the lists' first reads
			t.Fatal(err)
		}
		var a, b runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&a)
		const n = 5
		for range n {
			if _, err := p.ListIcons(ctx, db, q); err != nil {
				t.Fatal(err)
			}
		}
		runtime.ReadMemStats(&b)
		return (b.TotalAlloc - a.TotalAlloc) / n
	}
	typeAhead := ask(PictureListQuery{Search: "ser", Sort: SortBest, Size: 8})
	wide := ask(PictureListQuery{Search: "s", Sort: SortName, Size: 50})
	cats := ask(PictureListQuery{Size: 1})
	t.Logf("bytes allocated per request: type-ahead (q=ser, best, 8 rows) %d; q=s (50 rows) %d; no search (1 row) %d", typeAhead, wide, cats)
	if typeAhead > 2<<20 || wide > 2<<20 || cats > 2<<20 {
		t.Fatalf("a list request allocates more than 2 MB")
	}
}

// S3: a file check that fails for any reason but "not there" is said as couldn't-be-checked (never shown as fine,
// never as missing); a raster picture whose size can't be read says so, never shown as an SVG's no-size.
func TestListSaysAFileItCouldNotCheck(t *testing.T) {
	ctx := context.Background()
	db, p, _, _ := usedSetup(t)
	// A PNG's first bytes and no more, so its size can't be read (the door tells a kind by its first bytes).
	icon, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), "short"...), Name: "Short"})
	if err != nil {
		t.Fatal(err)
	}
	svg, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: svgBytes("s"), Name: "Line drawing"})
	if err != nil {
		t.Fatal(err)
	}
	l, err := p.ListIcons(ctx, db, PictureListQuery{Source: SourceYours})
	if err != nil {
		t.Fatal(err)
	}
	if r := rowNamed(t, l, icon.Ref); !r.SizeUnread || r.Unchecked || r.Missing {
		t.Fatalf("a PNG whose size can't be read: %+v", r)
	}
	if r := rowNamed(t, l, svg.Ref); r.SizeUnread || r.Unchecked {
		t.Fatalf("an SVG has no size to read: %+v", r)
	}
	stat := p.ops.stat
	p.ops.stat = func(path string) (os.FileInfo, error) {
		return nil, &os.PathError{Op: "stat", Path: path, Err: os.ErrPermission}
	}
	defer func() { p.ops.stat = stat }()
	l, err = p.ListIcons(ctx, db, PictureListQuery{Source: SourceYours})
	if err != nil {
		t.Fatal(err)
	}
	if r := rowNamed(t, l, icon.Ref); !r.Unchecked || r.Missing || r.SizeUnread {
		t.Fatalf("a file that couldn't be checked: %+v", r)
	}
}
