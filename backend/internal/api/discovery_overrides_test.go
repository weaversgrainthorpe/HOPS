package api

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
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
	if err := st.InsertResult(&discovery.Result{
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

// promotedTile is the one tile promote put in the Other folder of d1's first tab.
func promotedTile(t *testing.T, db *sql.DB) configdoc.Obj {
	t.Helper()
	root := storedDash(t, db, "d1")["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)
	for _, ch := range root["children"].([]any) {
		f := ch.(configdoc.Obj)
		if f["kind"] == "folder" && f["name"] == "Other" {
			tiles := f["content"].(configdoc.Obj)["children"].([]any)
			return tiles[len(tiles)-1].(configdoc.Obj)
		}
	}
	t.Fatal("no Other folder")
	return nil
}

func TestDiscoveryRowIcon_IsTheTilesIcon(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	scanID, rid := seedIconScan(t, db, "proxmox")

	code, resp := c.do("GET", "/api/discovery/scans/"+scanID, nil)
	if code != 200 {
		t.Fatalf("get scan: %d %v", code, resp)
	}
	row := resp["results"].([]any)[0].(map[string]any)
	if row["tileIconUrl"] != "/api/icons/dashboard/proxmox.svg" || row["tileIcon"] != nil {
		t.Fatalf("row icon = %v / %v", row["tileIcon"], row["tileIconUrl"])
	}
	if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(rid)); code != 200 {
		t.Fatalf("promote: %d %v", code, resp)
	}
	tile := promotedTile(t, db)
	if tile["iconUrl"] != row["tileIconUrl"] || tile["icon"] != nil {
		t.Fatalf("tile icon %v / %v, row showed %v", tile["icon"], tile["iconUrl"], row["tileIconUrl"])
	}
}

func TestDiscoveryAdd_AppliesEachOverride(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	scanID, rid := seedIconScan(t, db, "proxmox")
	ov := map[string]any{
		"edited": true, "name": "Hypervisor", "url": "https://pve.example.lan:8006/",
		"description": "The cluster", "openMode": "iframe", "size": "large",
		"icon": "mdi:server", "iconUrl": "", "iconBgColor": "#112233",
		"awayUrl":     "https://pve.example.invalid/",
		"statusCheck": map[string]any{"enabled": true, "timeoutSeconds": 7, "upCodes": "200-399", "mustContain": "Proxmox"},
		"color":       "#336699", "opacity": 80, "textOpacity": 90, "iconOpacity": 70, "textColor": "light",
	}
	if code, resp := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+rid, map[string]any{"overrides": ov}); code != 200 {
		t.Fatalf("patch: %d %v", code, resp)
	}
	if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(rid)); code != 200 {
		t.Fatalf("promote: %d %v", code, resp)
	}
	tile := promotedTile(t, db)
	want := map[string]any{
		"name": "Hypervisor", "url": "https://pve.example.lan:8006/", "description": "The cluster",
		"openMode": "iframe", "size": "large", "icon": "mdi:server", "iconBgColor": "#112233",
		"awayUrl": "https://pve.example.invalid/", "color": "#336699", "opacity": float64(80),
		"textOpacity": float64(90), "iconOpacity": float64(70), "textColor": "light",
	}
	for k, v := range want {
		if tile[k] != v {
			t.Errorf("tile %s = %v, want %v", k, tile[k], v)
		}
	}
	if _, has := tile["iconUrl"]; has {
		t.Errorf("the picked Iconify icon replaces the detector's image: iconUrl = %v", tile["iconUrl"])
	}
	if _, has := tile["edited"]; has {
		t.Error("the row's edited mark is not a tile field")
	}
	sc, _ := tile["statusCheck"].(configdoc.Obj)
	if sc["enabled"] != true || sc["timeoutSeconds"] != float64(7) || sc["upCodes"] != "200-399" || sc["mustContain"] != "Proxmox" {
		t.Errorf("statusCheck = %v", tile["statusCheck"])
	}
}

func TestDiscoveryAdd_NoIconChoiceKept(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	scanID, rid := seedIconScan(t, db, "proxmox")
	ov := map[string]any{"edited": true, "icon": "", "iconUrl": "", "noIcon": true}
	if code, resp := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+rid, map[string]any{"overrides": ov}); code != 200 {
		t.Fatalf("patch: %d %v", code, resp)
	}
	if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(rid)); code != 200 {
		t.Fatalf("promote: %d %v", code, resp)
	}
	tile := promotedTile(t, db)
	if tile["noIcon"] != true || tile["icon"] != nil || tile["iconUrl"] != nil {
		t.Fatalf("tile = %v", tile)
	}
}

// Each new field is checked as a normal tile save checks it, on the row's
// tile alone: refused when the row is saved (Done), and again at Add for a
// row stored by an older page. The message names the row by its name and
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
			// Stored by an older page: refused at Add, nothing written.
			if err := discovery.NewStore(db).UpdateResultCurate(scanID, rid, discovery.CuratePending, tc.ov); err != nil {
				t.Fatal(err)
			}
			before := storedDash(t, db, "d1")["revision"]
			code, resp = c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(rid))
			check("Add", code, resp)
			if after := storedDash(t, db, "d1")["revision"]; after != before {
				t.Errorf("revision %v → %v: something was written", before, after)
			}
			if res, _ := discovery.NewStore(db).GetResult(scanID, rid); res.CurateState == discovery.CuratePromoted {
				t.Error("the row was marked added")
			}
		})
	}
}

// Unknown settings and wrong types are refused when the row is saved (Save),
// naming the row and the dialog's label, and again at Add (an older stored row).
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
		if err := discovery.NewStore(db).UpdateResultCurate(scanID, rid, discovery.CuratePending, tc.ov); err != nil {
			t.Fatal(err)
		}
		code, resp = c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(rid))
		if code != 400 || !strings.Contains(resp["error"].(string), tc.want) {
			t.Errorf("promote %v: %d %v, want 400 naming %s", tc.ov, code, resp, tc.want)
		}
	}
}
