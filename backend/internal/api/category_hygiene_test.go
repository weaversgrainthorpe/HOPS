package api

import (
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Pentest 2026-11-21: the three kinds of category share the same hygiene.
// I1: invisible bidi and zero-width characters are removed from names;
// I2: a suggested id holds only a-z, 0-9 and dashes; F8: at most 200 of
// your own icon and background categories, with discovery's words.

const rlo, zwsp = "‮", "​"

func TestCategoryNamesLoseInvisibleCharacters(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	dirty := rlo + "nimdA" + zwsp + " lab"

	if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": "admin-lab", "name": dirty}); code != 200 {
		t.Fatalf("icon category: %d %v", code, out)
	}
	var name string
	if err := db.QueryRow(`SELECT name FROM icon_categories WHERE id = 'admin-lab'`).Scan(&name); err != nil || name != "nimdA lab" {
		t.Errorf("icon category name %q (%v)", name, err)
	}
	if code, out := c.do("PUT", "/api/icon-categories/admin-lab", map[string]any{"name": "Lab" + zwsp + "2"}); code != 200 {
		t.Fatalf("icon rename: %d %v", code, out)
	}
	_ = db.QueryRow(`SELECT name FROM icon_categories WHERE id = 'admin-lab'`).Scan(&name)
	if name != "Lab2" {
		t.Errorf("icon category renamed to %q", name)
	}

	code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": dirty})
	if code != 200 || out["name"] != "nimdA lab" {
		t.Errorf("background category: %d %v", code, out)
	}
	if code, out := c.do("PUT", "/api/backgrounds/categories/"+out["id"].(string), map[string]any{"name": "Sky" + rlo}); code != 200 {
		t.Errorf("background rename: %d %v", code, out)
	}
	if code, out := c.do("GET", "/api/backgrounds/categories", nil); code != 200 || strings.Contains(fmt.Sprint(out), rlo) {
		t.Errorf("background list: %d %v", code, out)
	}

	// Discovery's categories are on the tables (3.7b b13): the same names, read back from the list.
	_, th, _ := tablesInstall(t, "v2_basic.v31.json")
	tc := newClient(t, th)
	if ref := addCategory(t, tc, dirty, ""); listedCategory(t, tc, ref)["name"] != "nimdA lab" {
		t.Errorf("discovery category: %v", listedCategory(t, tc, ref))
	}
	// Only invisible characters: empty, refused.
	if code, _ := tc.do("POST", dcPath, map[string]any{"name": zwsp + rlo}); code != 400 {
		t.Errorf("invisible-only discovery name: %d", code)
	}
	if code, _ := c.do("POST", "/api/icon-categories", map[string]any{"id": "blank", "name": zwsp}); code != 400 {
		t.Errorf("invisible-only icon category name: %d", code)
	}
}

// Fix round 1 (review Minor 9): emoji stay whole. The zero-width joiner,
// variation selectors and tag characters are kept; only the bidi controls,
// U+200B and U+FEFF go.
func TestCategoryNamesKeepEmoji(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	_, th, _ := tablesInstall(t, "v2_basic.v31.json")
	tc := newClient(t, th)
	for i, name := range []string{
		"👨\u200d💻 Dev", // a ZWJ sequence
		"❤\ufe0f Fav",  // a variation selector
		"🏴\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f Scotland", // tag characters (the flag)
		"🇬🇧 UK",
	} {
		if got := listedCategory(t, tc, addCategory(t, tc, name, ""))["name"]; got != name {
			t.Errorf("discovery %d: %q, want %q", i, got, name)
		}
		code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": name})
		if code != 200 || out["name"] != name {
			t.Errorf("background %d: %d %q, want %q", i, code, out["name"], name)
		}
	}
	// The ones that go: every bidi control, U+200B and U+FEFF.
	dirty := "\u200eA\u200fB\u202aC\u202bD\u202cE\u202dF\u202eG\u2066H\u2067I\u2068J\u2069K\u200bL\ufeffM"
	if got := listedCategory(t, tc, addCategory(t, tc, dirty, ""))["name"]; got != "ABCDEFGHIJKLM" {
		t.Errorf("stripped: %q", got)
	}
}

func TestCategoryIDsAreSlugs(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	for i, id := range []string{`a"b`, "<b>", "Caps", "a b", "a/b", "é", strings.Repeat("a", 101)} {
		if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": id, "name": fmt.Sprint("N", i)}); code != 400 || out["error"] != badCategoryIDText {
			t.Errorf("icon id %q: %d %v", id, code, out)
		}
		if code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"id": id, "name": fmt.Sprint("B", i)}); code != 400 || out["error"] != badCategoryIDText {
			t.Errorf("background id %q: %d %v", id, code, out)
		}
	}
	if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": "home-lab-x1y2z3", "name": "Home lab"}); code != 200 {
		t.Errorf("a slug id: %d %v", code, out)
	}
	if code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": "No id"}); code != 200 || out["id"] == "" {
		t.Errorf("no id suggested: %d %v", code, out)
	}
}

func countOwnIconCategories(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM icon_categories WHERE is_preset = 0`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestIconAndBackgroundCategoriesCapped(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	for i := range maxOwnCategories - 5 {
		if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": fmt.Sprintf("c-%d", i), "name": fmt.Sprintf("C %d", i)}); code != 200 {
			t.Fatalf("icon %d: %d %v", i, code, out)
		}
		if code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": fmt.Sprintf("B %d", i)}); code != 200 {
			t.Fatalf("background %d: %d %v", i, code, out)
		}
	}
	for i := maxOwnCategories - 5; i < maxOwnCategories; i++ {
		if code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": fmt.Sprintf("B %d", i)}); code != 200 {
			t.Fatalf("background %d: %d %v", i, code, out)
		}
	}
	want := discovery.ErrCategoryLimit.Error()
	// Review Minor 10: adds at once never go past the cap.
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			c.do("POST", "/api/icon-categories", map[string]any{"id": fmt.Sprintf("race-%d", i), "name": fmt.Sprintf("Race %d", i)})
		})
	}
	wg.Wait()
	if n := countOwnIconCategories(t, db); n != maxOwnCategories {
		t.Errorf("%d own icon categories after parallel adds, want %d", n, maxOwnCategories)
	}
	if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": "one-more", "name": "One more"}); code != 400 || out["error"] != want {
		t.Errorf("icon 201st: %d %v", code, out)
	}
	if code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": "One more"}); code != 400 || out["error"] != want {
		t.Errorf("background 201st: %d %v", code, out)
	}
}
