package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Phase 3.9 b12b2: the old import's checks of refusals and away addresses (import_r18_test.go, on the old copy) run on the tables.

// A file refused as more than HOPS can import ends with what to do about that limit (was TestImportTooBigEndsByWhichLimit).
func TestImportTablesTooBigEndsByWhichLimit(t *testing.T) {
	tags := make([]string, 101)
	for i := range tags {
		tags[i] = fmt.Sprintf("tag%d", i)
	}
	heimdall, _ := json.Marshal([]map[string]any{{"title": "Plex", "url": "https://plex.example", "tags": tags}})
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	before := tablesDump(t, db)
	for _, tc := range []struct {
		name string
		file []byte
		want string
	}{
		{"nested too deep", []byte(`{"dashboards":` + strings.Repeat("[", 65) + strings.Repeat("]", 65) + `}`),
			"Not imported: the file is more than HOPS can import: it is nested more than 64 levels deep. Nothing was imported. " + r18DepthNext},
		{"YAML nested too deep", []byte("a: " + strings.Repeat("[", 65) + strings.Repeat("]", 65) + "\n"),
			"Not imported: the file is more than HOPS can import: it is nested more than 64 levels deep, or one of its repeated parts (YAML aliases) refers to itself. Nothing was imported. " + r18DepthNext},
		{"Heimdall, an app in too many tags", heimdall,
			`Not imported: the file is more than HOPS can import: the app "Plex" is in 101 tags (HOPS takes at most 100 tags for one app). Nothing was imported. ` + r18AppTagsNext},
		{"Heimdall's database, too many apps and tags", heimdallAppSQLite(t, 20001, 0),
			"Not imported: the file is more than HOPS can import: it has more than 20,000 apps and tags. Nothing was imported. " + r18HeimdallRowsNext},
		{"Heimdall's database, apps in tags too many times", heimdallAppSQLite(t, 2, 80001),
			"Not imported: the file is more than HOPS can import: its apps are in tags more than 80,000 times. Nothing was imported. " + r18HeimdallTagLinksNext},
	} {
		code, res := c.importFile(tc.file)
		if code != 400 || res["error"] != tc.want {
			t.Errorf("%s: got %d %v\nwant %q", tc.name, code, res["error"], tc.want)
		}
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused import changed something")
	}
}
