//go:build dev

package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// A row vanishing (replaceNow: as an old scan's replacement left it) made to
// land at a fixed point inside an Add or a row edit (the dev-build seams in
// discovery_testhook_dev.go): after the request has read its rows, before it
// writes. Run with `go test -tags dev
// -run Race` (the prerelease script and the release workflow do).

// A row edit (Done, a tick or a category) reads its row; the scan replaces it
// before the edit writes. Refused with results_gone (404), in words, never a
// 200 that wrote nothing; the replacement is untouched.
func TestRace_EditThenReplacement(t *testing.T) {
	for _, body := range []map[string]any{
		{"curateState": "selected", "overrides": map[string]any{"edited": true, "description": "Graphs"}},
		{"category": "monitoring"},
	} {
		router, db := setupTestRouter(t)
		c := newClient(t, router)
		seed(t, db)
		scanID, oldID := seedReplaceable(t, db, discovery.CuratePending)
		patchLoadedHook = func() { replaceNow(t, db, scanID, oldID) }
		code, resp := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+oldID, body)
		patchLoadedHook = nil
		msg, _ := resp["error"].(string)
		if code != 404 || resp["code"] != "results_gone" || !strings.Contains(msg, `"Grafana" at http://192.0.2.40:3000/`) || strings.Contains(msg, oldID) {
			t.Fatalf("patch %v: %d %v", body, code, resp)
		}
		rep, err := discovery.NewStore(db).GetResult(scanID, "fe-1")
		if err != nil || rep.CurateState != discovery.CuratePending || rep.CurateOverrides["description"] != nil || rep.Category == "monitoring" {
			t.Fatalf("replacement %+v %v: the refused edit was written", rep, err)
		}
	}
}
