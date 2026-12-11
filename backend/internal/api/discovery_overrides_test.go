package api

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Task 24 (#8): a Discovery row edited with the tile dialog. The row's
// overrides are the tile dialog's fields; Add creates the tile with them,
// checked by the checks a normal tile save runs.

// seedIconScan is seedScan with a detector icon on the result.
func seedIconScan(t *testing.T, db *sql.DB, icon string) (string, string) {
	t.Helper()
	st := discovery.NewStore(db)
	scanID, rid := "scan-icon-01", "result-icon-01"
	if _, err := st.CreateScan(scanID, "192.0.2.0/24", "light", "t", 1); err != nil {
		t.Fatal(err)
	}
	if err := seedOldResult(db, &discovery.Result{
		ID: rid, ScanID: scanID, Host: "192.0.2.30", Port: 8006, DetectorID: "core/proxmox",
		Confidence: "high", Category: discovery.CategoryOther, SuggestedName: "Proxmox",
		SuggestedIcon: icon, SuggestedURL: "https://192.0.2.30:8006/", CurateState: discovery.CuratePending,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetScanState(scanID, discovery.StateComplete, ""); err != nil {
		t.Fatal(err)
	}
	return scanID, rid
}

// Each new field is checked as a normal tile save checks it, on the row's
// tile alone: refused when the row is saved (Done). (Add's own check of a stored row is
// TestTablesDiscoveryAddRefusesABadOverride.) The message names the row by its name and
// address and the field by the dialog's label: no id, no JSON key.
func TestDiscoveryRow_ValidatesEachOverride(t *testing.T) {
	cases := []struct {
		name string
		ov   map[string]any
		want string
	}{
		{"away address", map[string]any{"awayUrl": "javascript:alert(1)"}, "Away address is"},
		{"status check timeout", map[string]any{"statusCheck": map[string]any{"enabled": true, "timeoutSeconds": 0}}, "Status check › Wait for an answer for"},
		{"status check codes", map[string]any{"statusCheck": map[string]any{"enabled": true, "upCodes": "abc"}}, "Status check › Only these answer codes"},
		{"status check unknown field", map[string]any{"statusCheck": map[string]any{"enabled": true, "bogus": 1}}, "bogus"},
		{"text colour", map[string]any{"color": "#000000", "textColor": "purple"}, "Text colour is"},
		{"icon address", map[string]any{"iconUrl": "/icons/../x.png"}, "Icon: its image address can't be used"},
		// Task 195: the same rule as every save: never a picture at an outside address, in any form.
		{"outside icon", map[string]any{"iconUrl": "ftp://icons.example.invalid/x.png"}, "Icon: it is a picture at a web address on another site"},
		{"description", map[string]any{"description": strings.Repeat("d", 5000)}, "Description is longer than 2,000 characters"},
		{"size", map[string]any{"size": "huge"}, "Size"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			scanID, rid := seedIconScan(t, db, "proxmox")
			check := func(what string, code int, resp map[string]any) {
				t.Helper()
				msg, _ := resp["error"].(string)
				if code != 400 {
					t.Fatalf("%s: %d %v, want 400", what, code, resp)
				}
				for _, w := range []string{tc.want, `"Proxmox" at https://192.0.2.30:8006/`} {
					if !strings.Contains(msg, w) {
						t.Errorf("%s: %q does not say %q", what, msg, w)
					}
				}
				for _, bad := range []string{"tile-", rowCheckID, "awayUrl", "statusCheck", "textColor", "iconUrl", "row-check"} {
					if strings.Contains(msg, bad) {
						t.Errorf("%s: %q shows %q", what, msg, bad)
					}
				}
			}
			code, resp := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+rid, map[string]any{"overrides": tc.ov})
			check("Save", code, resp)
			// Refused while the row's Edit… dialog is open: it says to click the dialog's Save (Task 51).
			if msg, _ := resp["error"].(string); !strings.HasSuffix(msg, " Change it and click Save.") || strings.Contains(msg, "Click Edit… on that row") {
				t.Errorf("Save: %q should end %q, without the Add hint", msg, " Change it and click Save.")
			}
		})
	}
}

// Unknown settings and wrong types are refused when the row is saved (Save),
// naming the row and the dialog's label.
func TestDiscoveryOverrides_UnknownOrWrongTypeRefused(t *testing.T) {
	for _, tc := range []struct {
		ov   map[string]any
		want string
	}{
		{map[string]any{"computer": "x"}, `"computer"`},
		{map[string]any{"opacity": "high"}, "Background opacity must be a number"},
		{map[string]any{"statusCheck": true}, "Status check must be a set of status check settings"},
		{map[string]any{"noIcon": "yes"}, "No icon must be on or off"},
	} {
		router, db := setupTestRouter(t)
		c := newClient(t, router)
		seed(t, db)
		scanID, rid := seedIconScan(t, db, "proxmox")
		code, resp := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+rid, map[string]any{"overrides": tc.ov})
		if code != 400 || !strings.Contains(resp["error"].(string), tc.want) || !strings.Contains(resp["error"].(string), "Proxmox") {
			t.Errorf("patch %v: %d %v, want 400 naming %s and the row", tc.ov, code, resp, tc.want)
		}
	}
}
