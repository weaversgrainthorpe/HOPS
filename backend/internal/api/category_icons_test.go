package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Task 82 and Task 87: a category of every kind can have its own icon (optional), and each kind's list
// is independent of the others (an icon category "A" and a background category "A" have nothing to do with each other, nor
// with the icon category an icon used as a category's icon sits in).

// The icon of an icon category is checked on create and on edit, by the rule every kind shares
// (categoryIconProblem): an Iconify name or a picture HOPS serves. None sent, or "", is no icon (Task 87).
func TestIconCategoryIconIsChecked(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	if _, err := db.Exec(`INSERT INTO icons (id, name, icon, category_id, image_url) VALUES ('up-pic','Up pic','', 'uploads','/icons/up-pic.png')`); err != nil {
		t.Fatal(err)
	}
	iconOf := func(id string) string {
		t.Helper()
		var icon string
		if err := db.QueryRow(`SELECT icon FROM icon_categories WHERE id = ?`, id).Scan(&icon); err != nil {
			t.Fatal(err)
		}
		return icon
	}
	// None sent: no icon (never a default folder).
	if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": "plain", "name": "Plain"}); code != 200 {
		t.Fatalf("create without icon: %d %v", code, out)
	}
	if got := iconOf("plain"); got != "" {
		t.Errorf("no icon sent gave %q", got)
	}
	// "" sent: no icon too.
	if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": "empty", "name": "Empty", "icon": ""}); code != 200 {
		t.Fatalf("create with empty icon: %d %v", code, out)
	}
	if got := iconOf("empty"); got != "" {
		t.Errorf("empty icon gave %q", got)
	}
	// An upload (a picture in Uploads) is a category's icon.
	if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": "pic", "name": "Pic", "icon": "/icons/up-pic.png"}); code != 200 {
		t.Fatalf("create with a picture: %d %v", code, out)
	}
	if got := iconOf("pic"); got != "/icons/up-pic.png" {
		t.Errorf("picture icon: %q", got)
	}
	// Refused on create: not an icon, a picture HOPS doesn't have, an unknown bundled name.
	for _, bad := range []string{"not an icon", "/icons/missing.png", "mdi:no-such-icon-at-all", "javascript:alert(1)", "https://example.invalid/x.png"} {
		if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": "bad", "name": "Bad", "icon": bad}); code != http.StatusBadRequest {
			t.Errorf("create with %q: %d %v", bad, code, out)
		}
	}
	// Edit: a good icon is saved; a bad one is refused and changes nothing; a missing one changes
	// nothing; "" clears it.
	if code, out := c.do("PUT", "/api/icon-categories/plain", map[string]any{"icon": "mdi:server"}); code != 200 {
		t.Fatalf("edit icon: %d %v", code, out)
	}
	if got := iconOf("plain"); got != "mdi:server" {
		t.Errorf("edited icon: %q", got)
	}
	for _, bad := range []string{"not an icon", "/icons/missing.png", "mdi:no-such-icon-at-all"} {
		if code, out := c.do("PUT", "/api/icon-categories/plain", map[string]any{"icon": bad}); code != http.StatusBadRequest {
			t.Errorf("edit with %q: %d %v", bad, code, out)
		}
	}
	if code, out := c.do("PUT", "/api/icon-categories/plain", map[string]any{"name": "Plainer"}); code != 200 {
		t.Fatalf("edit without icon: %d %v", code, out)
	}
	if got := iconOf("plain"); got != "mdi:server" {
		t.Errorf("a missing icon changed it: %q", got)
	}
	if code, out := c.do("PUT", "/api/icon-categories/plain", map[string]any{"icon": ""}); code != 200 {
		t.Fatalf("edit with empty icon: %d %v", code, out)
	}
	if got := iconOf("plain"); got != "" {
		t.Errorf("\"\" didn't clear the icon: %q", got)
	}
}

// The background category's icon is checked by the same rule, so an upload can be its icon too.
func TestBackgroundCategoryIconTakesAPicture(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	if _, err := db.Exec(`INSERT INTO icons (id, name, icon, category_id, image_url) VALUES ('up-pic','Up pic','', 'uploads','/icons/up-pic.png')`); err != nil {
		t.Fatal(err)
	}
	code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": "Holidays", "icon": "/icons/up-pic.png"})
	if code != 200 || out["icon"] != "/icons/up-pic.png" {
		t.Fatalf("create: %d %v", code, out)
	}
	id := out["id"].(string)
	if code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": "Bad", "icon": "/icons/missing.png"}); code != http.StatusBadRequest {
		t.Errorf("a missing picture: %d %v", code, out)
	}
	if code, out := c.do("PUT", "/api/backgrounds/categories/"+id, map[string]any{"icon": "/icons/missing.png"}); code != http.StatusBadRequest {
		t.Errorf("edit to a missing picture: %d %v", code, out)
	}
	if code, out := c.do("PUT", "/api/backgrounds/categories/"+id, map[string]any{"icon": "mdi:beach"}); code != 200 {
		t.Errorf("edit: %d %v", code, out)
	}
}

// Task 87: a background category's icon is optional. None sent, or "", is no icon (no folder-image
// default); on edit a missing icon changes nothing and "" clears it.
func TestBackgroundCategoryIconIsOptional(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	iconOf := func(id string) any {
		t.Helper()
		code, raw := c.raw("GET", "/api/backgrounds/categories", nil, "")
		var list []map[string]any
		if code != 200 || json.Unmarshal(raw, &list) != nil {
			t.Fatalf("list background categories: %d %s", code, raw)
		}
		for _, m := range list {
			if m["id"] == id {
				return m["icon"]
			}
		}
		t.Fatalf("category %s not listed", id)
		return nil
	}
	code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": "None sent"})
	if code != 200 || out["icon"] != "" {
		t.Fatalf("create without icon: %d %v", code, out)
	}
	code, out = c.do("POST", "/api/backgrounds/categories", map[string]any{"name": "Empty", "icon": ""})
	if code != 200 || out["icon"] != "" {
		t.Fatalf("create with empty icon: %d %v", code, out)
	}
	code, out = c.do("POST", "/api/backgrounds/categories", map[string]any{"name": "Beach", "icon": "mdi:beach"})
	if code != 200 || out["icon"] != "mdi:beach" {
		t.Fatalf("create with icon: %d %v", code, out)
	}
	id := out["id"].(string)
	if code, out := c.do("PUT", "/api/backgrounds/categories/"+id, map[string]any{"name": "Beaches"}); code != 200 {
		t.Fatalf("rename: %d %v", code, out)
	}
	if got := iconOf(id); got != "mdi:beach" {
		t.Errorf("a missing icon changed it: %v", got)
	}
	if code, out := c.do("PUT", "/api/backgrounds/categories/"+id, map[string]any{"icon": ""}); code != 200 {
		t.Fatalf("clear icon: %d %v", code, out)
	}
	if got := iconOf(id); got != "" {
		t.Errorf("\"\" didn't clear the icon: %v", got)
	}
}

// An icon category and a background category may both be called "A"; changing or deleting one leaves
// the other untouched; and a background category whose icon sits in icon category "A" is not tied to
// it: deleting "A" (its icons moved) leaves that icon, and so the background category's, working.
func TestCategoryKindsAreIndependent(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": "a", "name": "A", "icon": "mdi:folder", "order": 50}); code != 200 {
		t.Fatalf("icon category A: %d %v", code, out)
	}
	code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": "A"})
	if code != 200 {
		t.Fatalf("background category A: %d %v", code, out)
	}
	bgID := out["id"].(string)
	bgCat := func() map[string]any {
		t.Helper()
		code, raw := c.raw("GET", "/api/backgrounds/categories", nil, "")
		var list []map[string]any
		if code != 200 || json.Unmarshal(raw, &list) != nil {
			t.Fatalf("list background categories: %d %s", code, raw)
		}
		for _, m := range list {
			if m["id"] == bgID {
				return m
			}
		}
		return nil
	}

	// Renaming the icon category leaves the background category alone, and the other way round.
	if code, out := c.do("PUT", "/api/icon-categories/a", map[string]any{"name": "A2", "icon": "mdi:server"}); code != 200 {
		t.Fatalf("rename icon category: %d %v", code, out)
	}
	if m := bgCat(); m == nil || m["name"] != "A" || m["icon"] != "" {
		t.Fatalf("background category changed: %v", m)
	}
	if code, out := c.do("PUT", "/api/icon-categories/a", map[string]any{"name": "A"}); code != 200 {
		t.Fatalf("rename back: %d %v", code, out)
	}
	if code, out := c.do("PUT", "/api/backgrounds/categories/"+bgID, map[string]any{"name": "A3"}); code != 200 {
		t.Fatalf("rename background category: %d %v", code, out)
	}
	var name, icon string
	if err := db.QueryRow(`SELECT name, icon FROM icon_categories WHERE id = 'a'`).Scan(&name, &icon); err != nil || name != "A" || icon != "mdi:server" {
		t.Fatalf("icon category changed: %q %q %v", name, icon, err)
	}
	if code, out := c.do("PUT", "/api/backgrounds/categories/"+bgID, map[string]any{"name": "A"}); code != 200 {
		t.Fatalf("rename background back: %d %v", code, out)
	}

	// The background category's icon is a picture in icon category "A".
	if _, err := db.Exec(`INSERT INTO icons (id, name, icon, category_id, image_url) VALUES ('a-pic','A pic','', 'a','/icons/a-pic.png')`); err != nil {
		t.Fatal(err)
	}
	if code, out := c.do("PUT", "/api/backgrounds/categories/"+bgID, map[string]any{"icon": "/icons/a-pic.png"}); code != 200 {
		t.Fatalf("give the background category the picture: %d %v", code, out)
	}
	// Deleting icon category "A", its icons moved to Uploads: the background category keeps its icon,
	// and the icon still exists, so it still draws (and can still be chosen).
	if code, out := c.do("DELETE", "/api/icon-categories/a?moveTo=uploads", nil); code != 200 {
		t.Fatalf("delete icon category A: %d %v", code, out)
	}
	if m := bgCat(); m == nil || m["name"] != "A" || m["icon"] != "/icons/a-pic.png" {
		t.Fatalf("background category after the icon category went: %v", m)
	}
	var cat string
	if err := db.QueryRow(`SELECT category_id FROM icons WHERE image_url = '/icons/a-pic.png'`).Scan(&cat); err != nil || cat != "uploads" {
		t.Fatalf("the icon: %q %v", cat, err)
	}
	if code, out := c.do("PUT", "/api/backgrounds/categories/"+bgID, map[string]any{"icon": "/icons/a-pic.png"}); code != 200 {
		t.Errorf("the picture is still a valid icon: %d %v", code, out)
	}

	// Deleting the background category leaves an icon category called "A" (made again) alone.
	if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": "a", "name": "A", "icon": "mdi:folder"}); code != 200 {
		t.Fatalf("icon category A again: %d %v", code, out)
	}
	if code, out := c.do("DELETE", "/api/backgrounds/categories/"+bgID, nil); code != 200 {
		t.Fatalf("delete background category: %d %v", code, out)
	}
	if err := db.QueryRow(`SELECT name FROM icon_categories WHERE id = 'a'`).Scan(&name); err != nil || name != "A" {
		t.Fatalf("icon category after the background category went: %q %v", name, err)
	}
}

// Deleting a picture that is an icon category's or a background category's icon asks first, listing
// them, as for Discovery's categories (Task 80 C6); the usage list says so too.
func TestIconInUseByCategoriesIsListed(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	if _, err := db.Exec(`INSERT INTO icons (id, name, icon, category_id, image_url) VALUES ('cat-pic','Cat pic','', 'uploads','/icons/cat-pic.png')`); err != nil {
		t.Fatal(err)
	}
	if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": "pets", "name": "Pets", "icon": "/icons/cat-pic.png"}); code != 200 {
		t.Fatalf("icon category: %d %v", code, out)
	}
	code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": "Holidays", "icon": "/icons/cat-pic.png"})
	if code != 200 {
		t.Fatalf("background category: %d %v", code, out)
	}
	bgID := out["id"].(string)
	code, out = c.do("DELETE", "/api/icons/cat-pic", nil)
	if code != http.StatusConflict {
		t.Fatalf("delete: %d %v", code, out)
	}
	got := map[string]string{}
	for _, u := range out["usage"].([]any) {
		m := u.(map[string]any)
		got[m["kind"].(string)] = m["id"].(string) + "/" + m["name"].(string)
	}
	if got["icon-category"] != "pets/Pets" || got["background-category"] != bgID+"/Holidays" {
		t.Errorf("usage: %v", out["usage"])
	}
	_, out = c.do("GET", "/api/icons/usage", nil)
	if uses, _ := out["icons"].(map[string]any)["cat-pic"].([]any); len(uses) != 2 {
		t.Errorf("usage list: %v", out["icons"])
	}
}

// Task 82 fix round 1: when the icon check itself fails (here, the icon library can't be read), every
// caller says so with a 500 "Couldn't check the icon", never a 400 that reads as a bad icon: icon,
// background and Discovery categories, detectors and icon fingerprints (one add and one import line).
func TestIconCheckFailureIsAServerError(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	if _, err := db.Exec(`INSERT INTO icons (id, name, icon, category_id, image_url) VALUES ('up-pic','Up pic','', 'uploads','/icons/up-pic.png')`); err != nil {
		t.Fatal(err)
	}
	// Somewhere to edit: one category of each kind, made while the check works.
	if code, out := c.do("POST", "/api/icon-categories", map[string]any{"id": "pets", "name": "Pets", "icon": "mdi:folder"}); code != 200 {
		t.Fatalf("icon category: %d %v", code, out)
	}
	code, out := c.do("POST", "/api/backgrounds/categories", map[string]any{"name": "Holidays"})
	if code != 200 {
		t.Fatalf("background category: %d %v", code, out)
	}
	bgID := out["id"].(string)

	old := iconLookupQuery
	iconLookupQuery = `SELECT COUNT(*) FROM no_such_table WHERE image_url = ?`
	t.Cleanup(func() { iconLookupQuery = old })

	pic := "/icons/up-pic.png"
	for _, tc := range []struct {
		method, path string
		body         map[string]any
	}{
		{"POST", "/api/icon-categories", map[string]any{"id": "pics", "name": "Pics", "icon": pic}},
		{"PUT", "/api/icon-categories/pets", map[string]any{"icon": pic}},
		{"POST", "/api/backgrounds/categories", map[string]any{"name": "Trips", "icon": pic}},
		{"PUT", "/api/backgrounds/categories/" + bgID, map[string]any{"icon": pic}},
		{"POST", dcPath, map[string]any{"name": "Lab", "icon": pic}},
		{"POST", "/api/discovery/detectors", map[string]any{"name": "Lab app", "ports": []int{8123}, "titleContains": []string{"Lab"}, "icon": pic}},
		{"POST", fpPath, map[string]any{"hash": 4244, "name": "Lab print", "category": "other", "icon": pic}},
	} {
		code, out := c.do(tc.method, tc.path, tc.body)
		msg, _ := out["error"].(string)
		if code != http.StatusInternalServerError || !strings.HasPrefix(msg, "Couldn't check the icon") {
			t.Errorf("%s %s: %d %q (want 500 \"Couldn't check the icon…\")", tc.method, tc.path, code, msg)
		}
	}
	// Nothing was changed or added by the failed saves.
	var icon string
	if err := db.QueryRow(`SELECT icon FROM icon_categories WHERE id = 'pets'`).Scan(&icon); err != nil || icon != "mdi:folder" {
		t.Errorf("icon category changed: %q %v", icon, err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM icon_categories WHERE id = 'pics'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("icon category added: %d %v", n, err)
	}

	// An import line whose icon couldn't be checked is counted as a store error, not a quiet refusal.
	body, ct := fpMultipart(t, []byte("hash,name,category,icon\r\n4245,Lab print,other,"+pic+"\r\n"))
	w := c.rawReq("POST", fpPath+"/import", body, ct)
	var rep map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil {
		t.Fatalf("import: %d %s", w.Code, w.Body.String())
	}
	if rep["storeErrors"] != float64(1) || rep["added"] != float64(0) {
		t.Errorf("import report: %d %v", w.Code, rep)
	}
}
