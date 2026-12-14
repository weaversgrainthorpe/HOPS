package store

import (
	"testing"
)

// Phase 3.9 b12x (controller 2026-12-14): an icon file of the old data that has no name of its own (no entry in the
// old icon library) is named after what uses it, as the old import and the old start-up adoption named it ("Grafana",
// never its file name "beefcafe"): the first tile or folder in reading order, else the tab. The upgrade and an import
// keep this one rule (tenet 12); the import's side is api TestImportedIconFilesJoinTheLibrary.
func TestUpgradeNamesAnUnnamedIconFileAfterTheTileUsingIt(t *testing.T) {
	o := newOldFolder(t)
	o.put("icons/beefcafe.png", pngBytes("grafana"))
	o.put("icons/0badf00d.png", pngBytes("tab only"))
	o.put("icons/feedface.png", pngBytes("no name to use"))
	// "Other" comes first in the file but second in reading order (row 0 then row 4): the name is the first tile a
	// reader meets, "Grafana".
	doc := docJSON(t, `{"schemaVersion": 3, "layoutVersion": 3, "dashboards": [{"id": "d", "name": "Home", "path": "/home",
		"tabs": [{"id": "t", "name": "Main", "iconUrl": "/icons/0badf00d.png", "root": {"columns": 48, "children": [
		{"id": "o", "kind": "tile", "type": "link", "name": "Other", "url": "https://o.example.com", "iconUrl": "/icons/beefcafe.png",
			"placement": {"x": 0, "y": 4, "w": 4, "h": 4}},
		{"id": "g", "kind": "tile", "type": "link", "name": "Grafana", "url": "https://g.example.com", "iconUrl": "/icons/beefcafe.png",
			"placement": {"x": 0, "y": 0, "w": 4, "h": 4}},
		{"id": "n", "kind": "tile", "type": "link", "name": "  ", "url": "https://n.example.com", "iconUrl": "/icons/feedface.png",
			"placement": {"x": 4, "y": 0, "w": 4, "h": 4}}]}}]}]}`)
	run := mustConvertFolder(t, o.read(), nil, nil, doc, nil)
	for want, b := range map[string][]byte{"Grafana": pngBytes("grafana"), "Main": pngBytes("tab only"), "feedface": pngBytes("no name to use")} {
		var name string
		if err := run.db.QueryRow(`SELECT name FROM icons WHERE picture_sha256 = ?`, fingerprint(b)).Scan(&name); err != nil {
			t.Fatalf("%s: %v", want, err)
		}
		if name != want {
			t.Errorf("icon named %q, want %q", name, want)
		}
	}
}
