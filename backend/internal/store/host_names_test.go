package store

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Task 5.A5c: Other names for HOPS, kept as the trusted proxies are: one row each, the list saved whole or not
// at all, an empty list for none (its Reset).
func TestHostNamesList(t *testing.T) {
	db := created(t)
	if l, err := HostNames(bg, db); err != nil || len(l) != 0 {
		t.Fatalf("a fresh install: %v %v", l, err)
	}
	if err := SetHostNames(bg, db, []string{"NAS.example.lan.", "*.proxy.example.lan", "hops.example.lan"}); err != nil {
		t.Fatal(err)
	}
	got, err := HostNames(bg, db)
	if err != nil || !slices.Equal(got, []string{"*.proxy.example.lan", "hops.example.lan", "nas.example.lan"}) {
		t.Fatalf("%v %v, want each as kept, in name order", got, err)
	}
	for _, bad := range [][]string{{"https://hops.home.lan:8080/"}, {"hops.example.lan", "HOPS.example.lan"}, {"192.0.2.10"}, {""}} {
		err := SetHostNames(bg, db, bad)
		if plain, refused := asPlain(t, err); !refused || plain == "" {
			t.Errorf("%q: %q (refused %v), want a plain refusal", bad, plain, refused)
		}
	}
	if got, _ := HostNames(bg, db); len(got) != 3 {
		t.Errorf("a refused list changed the list: %v", got)
	}
	if err := SetHostNames(bg, db, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := HostNames(bg, db); len(got) != 0 {
		t.Errorf("an empty list kept %v", got)
	}
}

// A save that fails partway (the database refuses the second row) keeps the old list whole, and is never called
// the admin's mistake.
func TestAHostNamesWriteThatFailsPartwayChangesNothing(t *testing.T) {
	db := created(t)
	if err := SetHostNames(bg, db, []string{"hops.example.lan"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER fail_name BEFORE INSERT ON host_names WHEN NEW.name = 'nas.example.lan'
		BEGIN SELECT RAISE(ABORT, 'forced'); END`); err != nil {
		t.Fatal(err)
	}
	err := SetHostNames(bg, db, []string{"a.example.lan", "nas.example.lan"})
	if err == nil {
		t.Fatal("the forced failure was not returned")
	}
	if _, refused := asPlain(t, err); refused {
		t.Error("a database failure was called the admin's mistake")
	}
	if got, _ := HostNames(bg, db); !slices.Equal(got, []string{"hops.example.lan"}) {
		t.Errorf("a failed write left %v, want the old list", got)
	}
}

// The running HOPS holds the list in memory: a save changes it at once and tells its subscribers; a refused one
// changes nothing; the caller's copy isn't the service's own.
func TestLiveSettings_HostNamesChangeAtOnce(t *testing.T) {
	l := openLive(t)
	told := 0
	l.Subscribe(settings.KeyServerOtherNames, func() { told++ })
	if _, err := l.SetHostNames(bg, []string{"hops.example.lan"}); err != nil {
		t.Fatal(err)
	}
	if got := l.HostNames(); !slices.Equal(got, []string{"hops.example.lan"}) || told != 1 {
		t.Fatalf("names %v, told %d", got, told)
	}
	_, err := l.SetHostNames(bg, []string{"nas.example.lan", "nas.example.lan:8080"})
	if plain, refused := asPlain(t, err); !refused || !strings.Contains(plain, `"nas.example.lan:8080"`) {
		t.Errorf("a name with a port: %q (refused %v)", plain, refused)
	}
	if got := l.HostNames(); !slices.Equal(got, []string{"hops.example.lan"}) || told != 1 {
		t.Errorf("after the refusal: %v, told %d", got, told)
	}
	got := l.HostNames()
	got[0] = "changed"
	if l.HostNames()[0] == "changed" {
		t.Error("HostNames hands out the service's own list")
	}
	if _, err := l.SetHostNames(bg, nil); err != nil || len(l.HostNames()) != 0 || told != 2 {
		t.Errorf("Reset: %v %v, told %d", l.HostNames(), err, told)
	}
	if row := rowOf(t, l, settings.KeyServerOtherNames); row.Type != "host_list" || row.Chosen || len(row.List) != 0 {
		t.Errorf("the row after Reset: %+v", row)
	}
}

func rowOf(t *testing.T, l *LiveSettings, key string) SettingRow {
	t.Helper()
	f, err := l.Fresh(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range f.Rows() {
		if r.Key == key {
			return r
		}
	}
	t.Fatalf("no row for %s", key)
	return SettingRow{}
}

// A backup keeps the list (it is a setting, like the trusted proxies), so a restore brings it back.
func TestABackupKeepsTheOtherNames(t *testing.T) {
	f := newCarryFiles(t)
	db := openFile(t, f.live, "_pragma=foreign_keys(1)")
	if err := SetHostNames(bg, db, []string{"hops.example.lan", "*.proxy.example.lan"}); err != nil {
		t.Fatal(err)
	}
	closeDB(t, db)
	if err := Scrub(context.Background(), f.live); err != nil {
		t.Fatal(err)
	}
	db = openFile(t, f.live, "_pragma=foreign_keys(1)")
	wantRows(t, db, `SELECT name FROM host_names ORDER BY name`, "*.proxy.example.lan", "hops.example.lan")
}
