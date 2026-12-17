package configdoc

import (
	"strings"
	"testing"
)

// The verifier refuses a status-check setting of the wrong type below the dashboard (checkStatusChecks).
func TestVerifyDashboard_StatusChecksValues(t *testing.T) {
	mk := func(tabV, folderV, tileSC any) Obj {
		tile := Obj{"kind": "tile", "id": "x"}
		if tileSC != "absent" {
			tile["statusCheck"] = tileSC
		}
		folder := Obj{"kind": "folder", "id": "f", "size": "medium", "contentSize": "medium",
			"placement": Obj{"x": 0, "y": 0, "w": 6, "h": 12},
			"content":   Obj{"children": []any{tile}}}
		if folderV != "absent" {
			folder["statusChecksEnabled"] = folderV
		}
		tab := Obj{"id": "t", "root": Obj{"columns": RootColumns, "children": []any{folder}}}
		if tabV != "absent" {
			tab["statusChecksEnabled"] = tabV
		}
		d := validDashboardForStatusTest()
		d["tabs"] = []any{tab}
		return d
	}
	for _, ok := range []Obj{
		mk("absent", "absent", "absent"),
		mk(true, false, Obj{"enabled": true}),
		mk(false, true, Obj{"type": "http"}),
		mk(nil, nil, nil),
		mk("absent", "absent", Obj{"enabled": nil}),
		mk("absent", "absent", Obj{"enabled": false}),
	} {
		if err := VerifyDashboard(ok); err != nil {
			t.Errorf("valid tri-state rejected: %v", err)
		}
	}
	for name, bad := range map[string]Obj{
		"tab yes":         mk("yes", "absent", "absent"),
		"folder 1":        mk("absent", float64(1), "absent"),
		"tile enabled":    mk("absent", "absent", Obj{"enabled": "yes"}),
		"statusCheck str": mk("absent", "absent", "on"),
	} {
		err := VerifyDashboard(bad)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if msg := err.Error(); !strings.Contains(msg, "true") || !strings.Contains(msg, "false") {
			t.Errorf("%s: unclear message %v", name, err)
		}
	}
}

// validDashboardForStatusTest is a minimal dashboard VerifyDashboard accepts
// (tabs filled in by the caller).
func validDashboardForStatusTest() Obj {
	return Obj{
		"id": "d", "name": "D", "path": "/d", "revision": float64(1),
		"settings": Obj{
			"statusChecksEnabled": nil, "statusCheckIntervalMinutes": nil, "statusCheckTimeoutSeconds": nil,
			"editIdleTimeoutMinutes": nil, "animatedFolderBackgrounds": nil,
		},
	}
}
