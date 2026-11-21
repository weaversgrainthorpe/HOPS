package api

import (
	"fmt"
	"strings"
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

	if code, out := c.do("POST", dcPath, map[string]any{"name": dirty}); code != 201 || out["name"] != "nimdA lab" {
		t.Errorf("discovery category: %d %v", code, out)
	}
	// Only invisible characters: empty, refused.
	if code, _ := c.do("POST", dcPath, map[string]any{"name": zwsp + rlo}); code != 400 {
		t.Errorf("invisible-only discovery name: %d", code)
	}
	if code, _ := c.do("POST", "/api/icon-categories", map[string]any{"id": "blank", "name": zwsp}); code != 400 {
		t.Errorf("invisible-only icon category name: %d", code)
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

func TestIconAndBackgroundCategoriesCapped(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	for i := range maxOwnCategories {
		if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": fmt.Sprintf("c-%d", i), "name": fmt.Sprintf("C %d", i)}); code != 200 {
			t.Fatalf("icon %d: %d %v", i, code, out)
		}
		if code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": fmt.Sprintf("B %d", i)}); code != 200 {
			t.Fatalf("background %d: %d %v", i, code, out)
		}
	}
	want := discovery.ErrCategoryLimit.Error()
	if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": "one-more", "name": "One more"}); code != 400 || out["error"] != want {
		t.Errorf("icon 201st: %d %v", code, out)
	}
	if code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": "One more"}); code != 400 || out["error"] != want {
		t.Errorf("background 201st: %d %v", code, out)
	}
}
