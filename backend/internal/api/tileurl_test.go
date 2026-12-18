package api

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

const badTileURL = "javascript:alert(document.domain)"

// wantURLRefused: refused, in plain words naming the tile and its tab, with the dashboard and the address in the log
// line (review 3.6c list r17, R17-2; b5f part 8 F3: the screen names the tile, the log the dashboard). logs holds
// this save's log only. tile is how the tile is named: `the tile "A"`, with its folder when it is in one (b4w B4).
func wantURLRefused(t *testing.T, what string, code int, resp map[string]interface{}, logs *bytes.Buffer, tile, address string) {
	t.Helper()
	want := fmt.Sprintf(`Couldn't save the dashboard, nothing was changed: %s on the "Tab" tab: its address must start `+
		`with http://, https://, ftp://, ftps://, ssh:// or mailto:, or be a computer's name or address; javascript: and `+
		`data: addresses are refused.`, tile)
	refusedOnTables(t, what, code, resp, logs, "d1", want, "a dashboard change was refused", "detail="+address)
}

// linkAt is tablesTile id at address u.
func linkAt(id, u string, x, y int) map[string]any {
	n := tablesTile(id, x, y)
	n["link"].(map[string]any)["url"] = u
	return n
}

// addToFirstTab adds item to d's first tab (d as wireOf read it).
func addToFirstTab(d map[string]any, item map[string]any) {
	firstTab(d)["items"] = append(firstTab(d)["items"].([]any), item)
}

// A tile url outside the allow-list is refused on save, with nothing changed.
func TestTileURL_RefusedOnSave(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	d := v3Body(t, c, "d1")
	n := linkAt("bad", badTileURL, 0, 18)
	n["link"].(map[string]any)["openMode"] = "iframe"
	addToFirstTab(d, n)
	logs := problemLog(t)
	code, resp := v3Put(c, "d1", d, d["revision"])
	wantURLRefused(t, "save", code, resp, logs, `the tile "bad"`, badTileURL)
	assertNothingChanged(t, db, before, "a refused save")
	if strings.Contains(tablesDump(t, db), "javascript:") {
		t.Error("refused save was stored")
	}
}

// A v2 tile whose address v3 refuses (rdp:) does not make its dashboard
// unsaveable: unchanged it is kept; a changed or new refused address, and any
// javascript: one, is still refused.
// On the tables: the stored rdp: address is set straight in the tile's row, as an upgrade of released data keeps it.
func TestTileURL_StoredLegacyURLKeptOnSave(t *testing.T) {
	r, router, db := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	c := newClient(t, router)
	seed(t, db)
	setStored(t, r, `UPDATE link_tiles SET url = 'rdp://pc.lan' WHERE item_id = 'e1'`)

	d := v3Body(t, c, "d1")
	d["name"] = "Renamed"
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("save with the unchanged rdp: tile: got %d %v, want 200", code, resp)
	}
	if got := itemByID(v3Body(t, c, "d1"), "e1")["link"].(map[string]any)["url"]; got != "rdp://pc.lan" {
		t.Errorf("the stored rdp: address was not kept: %v", got)
	}

	for _, tc := range []struct {
		what          string
		edit          func(d map[string]any)
		tile, address string
	}{
		{"changed to another rdp: address", func(d map[string]any) {
			itemByID(d, "e1")["link"].(map[string]any)["url"] = "rdp://other.lan"
		}, `the tile "Example" in the folder "Group"`, "rdp://other.lan"},
		{"changed to javascript:", func(d map[string]any) {
			itemByID(d, "e1")["link"].(map[string]any)["url"] = badTileURL
		}, `the tile "Example" in the folder "Group"`, badTileURL},
		{"new rdp: tile", func(d map[string]any) { addToFirstTab(d, linkAt("fresh", "rdp://pc.lan", 0, 18)) }, `the tile "fresh"`, "rdp://pc.lan"},
	} {
		before := tablesDump(t, db)
		d = v3Body(t, c, "d1")
		tc.edit(d)
		logs := problemLog(t)
		code, resp := v3Put(c, "d1", d, d["revision"])
		wantURLRefused(t, tc.what, code, resp, logs, tc.tile, tc.address)
		assertNothingChanged(t, db, before, tc.what)
	}
}
