package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/sampleplace"
)

// The dashboard address rule (DashboardAddressProblem) is the store's save's, checked as the address
// was sent, so " /x" is refused on every route into the tables, never stored as "/ /x".

const spacedAddress = " /x"

// spacedRefusal fails unless err is the address rule's refusal of " /x" for the dashboard called name, in the words
// the save has always used.
func spacedRefusal(t *testing.T, route string, err error, name string) {
	t.Helper()
	var r *Refusal
	want := `Not saved: the address of the dashboard "` + name + `" can't be used. Remove the spaces at the start or end of the address.`
	if !errors.As(err, &r) || r.Plain() != want {
		t.Fatalf("%s: %v\nwant the refusal %q", route, err, want)
	}
	if r.Detail() == "" {
		t.Fatalf("%s: the refusal has no detail for the log", route)
	}
}

// noSpacedAddress fails if any dashboard row holds an address with a space next to its slash.
func noSpacedAddress(t *testing.T, db *sql.DB, route string) {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM dashboards WHERE path LIKE '/ %' OR path LIKE '% '`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%s stored %d dashboard(s) at an address with spaces", route, n)
	}
}

func TestEveryStoreSaveRefusesAnAddressAsSent(t *testing.T) {
	ctx := context.Background()
	t.Run("save (and create)", func(t *testing.T) {
		db := created(t)
		d := sample()
		d.Path = spacedAddress
		_, err := SaveDashboard(ctx, db, d, 0)
		spacedRefusal(t, "a new dashboard", err, "Home")
		noSpacedAddress(t, db, "a new dashboard")
		d = sample()
		mustSave(t, db, d, 0)
		d.Path = spacedAddress
		_, err = SaveDashboard(ctx, db, d, 1)
		spacedRefusal(t, "a save", err, "Home")
		noSpacedAddress(t, db, "a save")
	})
	t.Run("save as new", func(t *testing.T) {
		db, a, _ := two(t)
		d := clone(t, a)
		d.Path = spacedAddress
		_, err := SaveAsNewDashboard(ctx, db, d, func(*Dashboard, []IndexEntry) error { return nil })
		spacedRefusal(t, "save as new", err, "Home")
		noSpacedAddress(t, db, "save as new")
	})
	t.Run("duplicate", func(t *testing.T) {
		db, a, _ := two(t)
		_, err := DuplicateDashboard(ctx, db, a.ID, renamed("Home (Copy)", spacedAddress))
		spacedRefusal(t, "duplicate", err, "Home (Copy)")
		noSpacedAddress(t, db, "duplicate")
	})
	t.Run("transfer", func(t *testing.T) {
		db, a, b := two(t)
		src, dst := moveAway(t, a, b)
		dst.Path = spacedAddress
		_, err := SaveDashboards(ctx, db, MoveOrCopy, []Write{{Dashboard: src, Base: 1}, {Dashboard: dst, Base: 1}}, nil)
		spacedRefusal(t, "transfer", err, "Other")
		noSpacedAddress(t, db, "transfer")
	})
	t.Run("the conversion's save (Sample, import, upgrade)", func(t *testing.T) {
		db := created(t)
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		d := sample()
		d.Path = spacedAddress
		_, err = saveConverted(ctx, tx, d)
		spacedRefusal(t, "the conversion's save", err, "Home")
	})
	// An address only gains its slash, as before: "home" is stored as "/home".
	t.Run("one form", func(t *testing.T) {
		db := created(t)
		d := sample()
		d.Path = "home"
		tree, err := SaveDashboard(ctx, db, d, 0)
		if err != nil || tree.Dashboard.Path != "/home" {
			t.Fatalf("SaveDashboard(home) = %v, %v; want it stored at /home", tree, err)
		}
	})
}

func TestASampleWithASpacedAddressFailsTheOneSampleCheck(t *testing.T) {
	old := sampleplace.SampleConfig
	sampleplace.SampleConfig = strings.Replace(old, `"path": "/sample-3-2"`, `"path": " /sample-3-2"`, 1)
	if sampleplace.SampleConfig == old {
		t.Fatal("the Sample has no dashboard at /sample-3-2 to break")
	}
	t.Cleanup(func() { sampleplace.SampleConfig = old })
	if _, err := sampleplace.SampleDoc(); err != nil {
		t.Fatalf("the broken Sample must still read as a Sample: %v", err)
	}
	if err := SampleProblem(context.Background(), t.TempDir()); !errors.Is(err, ErrSampleBroken) {
		t.Fatalf("SampleProblem = %v; want ErrSampleBroken", err)
	}
}

// Released HOPS 2.2.1 kept any address typed in Settings › Dashboards (no check), and HOPS 3.0 and 3.1 carried it on
// through their upgrade (they checked an address only when it was changed). So the upgrade never refuses one the rule
// refuses: like an address another dashboard has, the dashboard gets the address it opened at, /<id>, and the report
// lists it, saying why and what to do. An id the rule refuses too gives a plain /dashboard.
func TestConvertGivesAnUnusableAddressAnother(t *testing.T) {
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(`{"schemaVersion": 3, "layoutVersion": 3, "dashboards": [
		{"id": "lead", "name": "Lead", "path": " /x", "tabs": []},
		{"id": "trail", "name": "Trail", "path": "/y ", "tabs": []},
		{"id": "page", "name": "Page", "path": "/Settings", "tabs": []},
		{"id": "slash", "name": "Slash", "path": "/a\\b", "tabs": []},
		{"id": "ctl", "name": "Control", "path": "/c\u0007", "tabs": []},
		{"id": "admin", "name": "Admin", "path": "/admin/x", "tabs": []},
		{"id": "fine", "name": "Fine", "path": "/fine", "tabs": []},
		{"id": "photos", "name": "Pictures", "path": "/pictures", "tabs": []},
		{"id": "robots", "name": "Robots", "path": "/robots.txt", "tabs": []},
		{"id": "settings", "name": "No address", "tabs": []}]}`), &doc); err != nil {
		t.Fatal(err)
	}
	got, err := convertInto(t, created(t), doc, nil)
	if err != nil {
		t.Fatalf("the upgrade was refused: %v", err)
	}
	edit := "To choose another address: open the dashboard, click the pencil in the top bar, then "
	for id, want := range map[string]struct{ path, why string }{
		"lead":  {"/lead", "its address had spaces at its start or end, which an address can't have, so it now has /lead. Bookmarks to its old address don't open it: change them to /lead."},
		"trail": {"/trail", "its address had spaces at its start or end, which an address can't have, so it now has /trail. Bookmarks to its old address don't open it: change them to /trail."},
		"page":  {"/page", "its address starts with /settings, one of HOPS's own pages, so it now has /page. Bookmarks to its old address don't open it: change them to /page."},
		"slash": {"/slash", "its address had a backslash or another character an address can't have, so it now has /slash. Bookmarks to its old address don't open it: change them to /slash."},
		"ctl":   {"/ctl", "its address had a backslash or another character an address can't have, so it now has /ctl. Bookmarks to its old address don't open it: change them to /ctl."},
		"admin": {"/dashboard", "its address starts with /admin, one of HOPS's own pages, so it now has /dashboard. Bookmarks to its old address don't open it: change them to /dashboard."},
		// A file HOPS serves at its root: such a dashboard never opened by its address (3.1.0 served the file too).
		"robots": {"/robots", "its address starts with /robots.txt, one of HOPS's own files, so it now has /robots. Bookmarks to its old address don't open it: change them to /robots."},
		// No address of its own, and the one it opened at (/<its id>) is one of HOPS's pages (b4w B5).
		"settings": {"/dashboard-2", "it had no address of its own, and the one it opened at starts with /settings, one of HOPS's own pages, so it now has /dashboard-2. Bookmarks to its old address don't open it: change them to /dashboard-2."},
	} {
		if p := got.trees[id].Dashboard.Path; p != want.path {
			t.Errorf("%s: stored at %q, want %q", id, p, want.path)
		}
		c := changeOf(t, got, id, "path")
		w := c.Words()
		if c.Kind != ChangeAddressGiven || !strings.Contains(w, want.why+" "+edit) {
			t.Errorf("%s: %q", id, w)
		}
		if !c.LookAt() {
			t.Errorf("%s: the line asks the admin to choose an address, so it isn't nothing-to-do", id)
		}
	}
	if p := got.trees["fine"].Dashboard.Path; p != "/fine" {
		t.Errorf("fine: %q", p)
	}
	noChangeFor(t, got, "fine")
	// "Pictures" keeps the address a released HOPS gave it: /pictures opens the page (Task 6.2).
	if p := got.trees["photos"].Dashboard.Path; p != "/pictures" {
		t.Errorf("photos: %q", p)
	}
	noChangeFor(t, got, "photos")
}

// A dashboard's address is stored in its one form, with no slash at its end either (layout review #5, Task 5.A3b): the
// browser opens "/media/" as the route "media", which a stored "/media/" never matched, so such a dashboard opened
// only at /<its id>, and "/media" and "/media/" could be two dashboards.
func TestASaveStoresAnAddressWithNoSlashAtItsEnd(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	d := sample()
	d.Path = "//media//"
	mustSave(t, db, d, 0)
	var p string
	if err := db.QueryRowContext(ctx, `SELECT path FROM dashboards WHERE id = ?`, d.ID).Scan(&p); err != nil {
		t.Fatal(err)
	}
	if p != "/media" {
		t.Fatalf("stored at %q, want /media", p)
	}
}

// Released 3.1.0 kept an address with a slash at its end (its rule trimmed only the leading ones). The upgrade stores
// it in the one form; when that is another dashboard's address, the dashboard keeps the one it opened at, /<id>, and
// the listing says so, as for any address taken.
func TestConvertStoresAnAddressWithNoSlashAtItsEnd(t *testing.T) {
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(`{"schemaVersion": 3, "layoutVersion": 3, "dashboards": [
		{"id": "alone", "name": "Alone", "path": "/films/", "tabs": []},
		{"id": "first", "name": "First", "path": "/media", "tabs": []},
		{"id": "second", "name": "Second", "path": "/media/", "tabs": []}]}`), &doc); err != nil {
		t.Fatal(err)
	}
	got, err := convertInto(t, created(t), doc, nil)
	if err != nil {
		t.Fatalf("the upgrade was refused: %v", err)
	}
	for id, want := range map[string]string{"alone": "/films", "first": "/media", "second": "/second"} {
		if p := got.trees[id].Dashboard.Path; p != want {
			t.Errorf("%s: stored at %q, want %q", id, p, want)
		}
	}
	noChangeFor(t, got, "alone")
	noChangeFor(t, got, "first")
	if c := changeOf(t, got, "second", "path"); c.Kind != ChangeAddressGiven || c.Reason != reasonAddressTaken {
		t.Errorf("second: %+v, want the address-taken line", c)
	}
}

// The route opens a dashboard's address of one part only (/[dashboard]; released 3.1.0 had the same route), so an
// address like /home/media could be stored but never opened. The save refuses it, saying what to use instead (Task
// 5.A3c, owner 2026-12-20).
func TestASaveRefusesAnAddressOfSeveralParts(t *testing.T) {
	db := created(t)
	d := sample()
	d.Path = "/home/media"
	_, err := SaveDashboard(context.Background(), db, d, 0)
	var r *Refusal
	want := `Not saved: the address of the dashboard "Home" can't be used. The address has a "/" in the middle, so it ` +
		`can't be opened. Use one word, such as /home-media.`
	if !errors.As(err, &r) || r.Plain() != want {
		t.Fatalf("SaveDashboard(/home/media) = %v\nwant the refusal %q", err, want)
	}
	// A slash at either end is still only trimmed.
	d.Path = "//media/"
	mustSave(t, db, d, 0)
}

// Released data may hold an address of several parts. The upgrade (and a restore of a 3.1 backup) gives it the same
// address in one part, each "/" inside it made "-"; when that is taken, the next free one, as for any address. Each is
// listed, saying why and what to change. One that is also one of HOPS's own pages is given another as before.
func TestConvertGivesAnAddressOfSeveralPartsOnePart(t *testing.T) {
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(`{"schemaVersion": 3, "layoutVersion": 3, "dashboards": [
		{"id": "media", "name": "Media", "path": "/home/media", "tabs": []},
		{"id": "taken", "name": "Taken", "path": "/a/b/", "tabs": []},
		{"id": "ab", "name": "AB", "path": "/a-b", "tabs": []}]}`), &doc); err != nil {
		t.Fatal(err)
	}
	got, err := convertInto(t, created(t), doc, nil)
	if err != nil {
		t.Fatalf("the upgrade was refused: %v", err)
	}
	edit := "To choose another address: open the dashboard, click the pencil in the top bar, then Dashboard in the bar at " +
		"the bottom, then Settings, and change Address"
	for id, want := range map[string]struct{ path, why string }{
		"media": {"/home-media", `its address, /home/media, has a "/" in the middle, which HOPS can't open, so it now has ` +
			`/home-media. Bookmarks to its old address don't open it: change them to /home-media. ` + edit},
		"taken": {"/a-b-2", `its address, /a/b/, has a "/" in the middle, which HOPS can't open, so it now has /a-b-2. ` +
			`Bookmarks to its old address don't open it: change them to /a-b-2. ` + edit},
	} {
		if p := got.trees[id].Dashboard.Path; p != want.path {
			t.Errorf("%s: stored at %q, want %q", id, p, want.path)
		}
		c := changeOf(t, got, id, "path")
		if w := c.Words(); c.Kind != ChangeAddressGiven || c.Reason != reasonAddressOnePart || !strings.Contains(w, want.why) {
			t.Errorf("%s: %+v\n%q", id, c, w)
		}
		if !c.LookAt() {
			t.Errorf("%s: the line asks the admin to change bookmarks, so it isn't nothing-to-do", id)
		}
	}
	if p := got.trees["ab"].Dashboard.Path; p != "/a-b" {
		t.Errorf("ab: %q", p)
	}
	noChangeFor(t, got, "ab")
}
