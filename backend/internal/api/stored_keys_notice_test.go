package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 166 fix round (owner, 2026-11-25): once, after the update, one notice lists the tiles whose stored
// address or away address holds a password or key, by tile and dashboard name, never the key, with how
// to edit one. Nothing is changed by itself, and it isn't made again at the next start.
func TestStoredKeysNoticeOnce(t *testing.T) {
	legacy := legacyDash("Home")
	entry := legacy["tabs"].([]any)[0].(map[string]any)["groups"].([]any)[0].(map[string]any)["entries"].([]any)[0].(map[string]any)
	entry["name"] = "Plex"
	entry["url"] = "https://plex.example.com/web?X-Plex-Token=SECRET-STORED&page=1"
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacy}})
	if err != nil {
		t.Fatal(err)
	}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "tile" {
			n[configdoc.AwayURLKey] = "https://admin:SECRET-PW@plex.example.com/"
		}
		return true
	})
	b, _ := json.Marshal(doc)
	r, h, db := setupTestRouterCore(t, string(b), nil, nil, t.TempDir())
	c := newClient(t, h)

	code, cfg := c.do("GET", "/api/config", nil)
	if code != 200 {
		t.Fatalf("config: %d", code)
	}
	var text, id string
	ns, _ := cfg["notices"].([]any)
	for _, n := range ns {
		m, _ := n.(map[string]any)
		if s, _ := m["id"].(string); strings.HasPrefix(s, noticeStoredKeysPrefix) {
			text, id = m["text"].(string), s
		}
	}
	if !strings.Contains(text, `"Plex" on dashboard "Home" (its address and its away address)`) ||
		!strings.Contains(text, tileDialogHow) {
		t.Fatalf("notice: %q (all: %v)", text, ns)
	}
	if strings.Contains(text, "SECRET") {
		t.Errorf("the notice quotes a key: %q", text)
	}
	// Nothing changed by itself.
	if s, _ := json.Marshal(storedDoc(t, db)); !strings.Contains(string(s), "SECRET-STORED") {
		t.Error("the stored address was changed")
	}
	// Done once: the check doesn't run again (a dismissed notice never comes back).
	if code, _ := c.do("POST", "/api/notices/"+id+"/dismiss", nil); code != 200 {
		t.Fatalf("dismiss: %d", code)
	}
	r.storedKeysOnce()
	_, cfg = c.do("GET", "/api/config", nil)
	if strings.Contains(fmtJSON(cfg), noticeStoredKeysPrefix) {
		t.Errorf("shown again: %v", cfg["notices"])
	}
}

func fmtJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// R4: a notice that can't be saved is shown this run, says HOPS checks again at the next start, and the
// check isn't marked done.
func TestStoredKeysNoticeUnsavedIsRetried(t *testing.T) {
	legacy := legacyDash("Home")
	entry := legacy["tabs"].([]any)[0].(map[string]any)["groups"].([]any)[0].(map[string]any)["entries"].([]any)[0].(map[string]any)
	entry["url"] = "https://plex.example.com/web?X-Plex-Token=SECRET-STORED"
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacy}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(doc)
	r, h, db := setupTestRouterCore(t, string(b), nil, nil, t.TempDir())
	// Start over as if the first start's save had failed: no marker, and no armed_notices table to save in.
	if _, err := db.Exec("DELETE FROM once_markers WHERE name = ?", storedKeysMarker); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM armed_notices"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("ALTER TABLE armed_notices RENAME TO armed_notices_gone"); err != nil {
		t.Fatal(err)
	}
	r.keyNotes = sizeNoteState{}
	r.storedKeysOnce()
	_, cfg := newClient(t, h).do("GET", "/api/config", nil)
	if s := fmtJSON(cfg["notices"]); !strings.Contains(s, "HOPS checks again and shows it when it next starts") {
		t.Errorf("notices: %s", s)
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM once_markers WHERE name = ?", storedKeysMarker).Scan(&n); err != nil || n != 0 {
		t.Errorf("marked done although the notice wasn't saved (%d, %v)", n, err)
	}
}
