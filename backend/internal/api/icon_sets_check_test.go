package api

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/iconsets"
)

// Task 171: the built-in icon sets are checked at start. Whole sets show no notice.
func TestIconSetsCheck_WholeSetsNoNotice(t *testing.T) {
	r, _, _ := setupOldHarnessForB5eCore(t, "", nil, nil, t.TempDir())
	if _, ok := r.iconSetsNotice(); ok {
		t.Fatal("whole icon sets show a notice")
	}
}

// The notice names only the sets, in plain words, says what the user sees, what to do and where to
// report it; the technical why (checksum, packed data, a raw error) stays in the log (review M2).
func checkIconSetNotice(t *testing.T, r *Router, wantSets string) {
	t.Helper()
	n, ok := r.iconSetsNotice()
	if !ok || !n.Sticky || n.Level != "warning" {
		t.Fatalf("iconSetsNotice = %+v, %v", n, ok)
	}
	want := "HOPS couldn't read some of the icons that come with it: " + wantSets +
		". Tiles, folders and tabs that use them show HOPS's plain icon instead. Reinstall HOPS the way you installed it; " +
		"if that doesn't fix it, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue. Settings › Logs has the technical reason, until HOPS next restarts."
	if n.Text != want {
		t.Errorf("notice:\n got %q\nwant %q", n.Text, want)
	}
	for _, jargon := range []string{"checksum", "pack", "gzip", "%!", "block", "\n"} {
		if strings.Contains(n.Text, jargon) {
			t.Errorf("notice says %q: %q", jargon, n.Text)
		}
	}
}

func TestIconSetsCheck_DamagedSetIsAStickyNotice(t *testing.T) {
	r, _, db := setupOldHarnessForB5eCore(t, "", nil, nil, t.TempDir())
	r.checkIconSets(func() []iconsets.Problem {
		return []iconsets.Problem{
			{Prefix: "simple-icons", Err: errors.New("the simple-icons icon pack is damaged in this build (its checksum doesn't match)")},
			{Prefix: "mdi", Err: errors.New("missing")},
			{Prefix: "fa6-solid", Err: errors.New("x")},
			{Prefix: "fa6-brands", Err: errors.New("y")},
		}
	})
	checkIconSetNotice(t, r, "the Material Design icons, the Simple Icons and the Font Awesome icons")
	stored, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range r.currentNotices(stored) {
		found = found || c.ID == noticeIconSetsDamaged
	}
	if !found {
		t.Fatal("the icon set notice is not in the current notices")
	}
}

// Review M3: a set that fails to read AFTER start (a lookup) raises the same sticky notice, and the
// route answers a plain error (the page then draws HOPS's plain icon).
func TestIconRouteFailure_RaisesTheNotice(t *testing.T) {
	r := &Router{}
	iconSubsetForTest = func(prefix string, names []string) ([]byte, error) {
		return nil, errors.New("the mdi icon pack is damaged in this build (block 3 can't be unpacked: flate: corrupt input)")
	}
	defer func() { iconSubsetForTest = nil }()
	w := httptest.NewRecorder()
	r.serveIconifySet(w, httptest.NewRequest("GET", "/api/icons/iconify/mdi.json?icons=server", nil))
	if w.Code != 500 {
		t.Fatalf("code %d", w.Code)
	}
	var out struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out.Error != "Couldn't read the Material Design icons that come with HOPS. Reload the page; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts)." {
		t.Errorf("route error %q", out.Error)
	}
	if strings.Contains(out.Error, "flate") || strings.Contains(out.Error, "block") {
		t.Errorf("raw error in the answer: %q", out.Error)
	}
	checkIconSetNotice(t, r, "the Material Design icons")
}

// Phase 3.4: the sets' own categories can't be read at start → a sticky notice for the admin, never an empty
// category list passed off as "none".
func TestIconSetCategoriesUnreadableIsAStickyNotice(t *testing.T) {
	r, _, db := setupOldHarnessForB5eCore(t, "", nil, nil, t.TempDir())
	r.checkIconSetCategories(func() error { return errors.New("read the icon sets' categories: gzip: invalid header") })
	stored, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	var got *notice
	for _, c := range r.currentNotices(stored) {
		if c.ID == noticeIconSetCategories {
			got = &c
		}
	}
	if got == nil || !got.Sticky || got.Level != "warning" {
		t.Fatalf("notice = %+v, want a sticky warning", got)
	}
	// Every set with categories of its own is named, Iconoir too (Task R3.6c-IC).
	if !strings.Contains(got.Text, "Settings › Icons") || strings.Contains(got.Text, "gzip") ||
		!strings.Contains(got.Text, "the Material Design, Font Awesome and Iconoir icons") {
		t.Errorf("notice text %q", got.Text)
	}
	r2, _, db2 := setupOldHarnessForB5eCore(t, "", nil, nil, t.TempDir())
	r2.checkIconSetCategories(func() error { return nil })
	stored2, _ := configdoc.Load(db2)
	for _, c := range r2.currentNotices(stored2) {
		if c.ID == noticeIconSetCategories {
			t.Fatal("a notice when the categories read")
		}
	}
}
