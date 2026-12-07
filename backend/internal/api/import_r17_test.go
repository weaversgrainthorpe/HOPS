package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Review 3.6c list r16, R16-1 (R29 4 + 7, tenet 12, R4): a file refused for its size or its depth is never told to move
// "a setup" with HOPS backups alone, ends the same way wherever it is caught, and a deep file is not called "too big".

// The one ending, written out here so a change to it is a change to this test.
const r17TooBigNext = "To bring in a file this big, split it into smaller files and import each one; to move a whole HOPS setup to another HOPS, use Settings › Backups: download a backup here and upload it there."

func TestImportTooDeepHasTheOneEnding(t *testing.T) {
	router, _ := setupTestRouter(t)
	deep := `{"dashboards":` + strings.Repeat("[", 65) + strings.Repeat("]", 65) + `}`
	code, res := newClient(t, router).importFile([]byte(deep))
	t.Logf("IMPORT refusal (nested too deep): %v", res["error"])
	want := "Not imported: the file is more than HOPS can import: it is nested more than 64 levels deep. Nothing was imported. " + r17TooBigNext
	if code != 400 || res["error"] != want {
		t.Errorf("got %d %v\nwant %q", code, res["error"], want)
	}
}

// The same refusal caught inside a converter (Homer, Dashy, Heimdall) ends the same way.
func TestImportTooBigInAConverterHasTheOneEnding(t *testing.T) {
	const placements = "Not imported: the file is more than HOPS can import: it would make more than 5,000 tiles and folders on one dashboard (the limit for one dashboard). Nothing was imported. " + r17TooBigNext
	var homer strings.Builder
	homer.WriteString("title: t\nservices:\n  - name: G\n    items:\n")
	for i := 0; i < 5001; i++ {
		fmt.Fprintf(&homer, "      - {name: t%d, url: \"https://a.example/%d\"}\n", i, i)
	}
	var dashy strings.Builder
	dashy.WriteString("pageInfo: {title: t}\nsections:\n  - name: G\n    items:\n")
	for i := 0; i < 5001; i++ {
		fmt.Fprintf(&dashy, "      - {title: t%d, url: \"https://a.example/%d\"}\n", i, i)
	}
	tags := make([]string, 101)
	for i := range tags {
		tags[i] = fmt.Sprintf("tag%d", i)
	}
	heimdall, _ := json.Marshal([]map[string]any{{"title": "Plex", "url": "https://plex.example", "tags": tags}})
	for _, c := range []struct {
		name string
		file []byte
		want string
	}{
		{"Homer", []byte(homer.String()), placements},
		{"Dashy", []byte(dashy.String()), placements},
		{"Heimdall", heimdall, `Not imported: the file is more than HOPS can import: the app "Plex" is in 101 tags (HOPS takes at most 100 tags for one app). Nothing was imported. ` + r17TooBigNext},
	} {
		router, _ := setupTestRouter(t)
		code, res := newClient(t, router).importFile(c.file)
		t.Logf("IMPORT refusal (%s, too big): %v", c.name, res["error"])
		if code != 400 || res["error"] != c.want {
			t.Errorf("%s: got %d %v\nwant %q", c.name, code, res["error"], c.want)
		}
	}
}
