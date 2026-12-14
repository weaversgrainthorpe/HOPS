package api

import (
	"fmt"
	"strings"
	"testing"
)

// Review 3.6c list r16, R16-1 (R29 4 + 7, tenet 12, R4): a file refused for its size or its depth is never told to move
// "a setup" with HOPS backups alone, ends the same way wherever it is caught, and a deep file is not called "too big".

// The one ending, written out here so a change to it is a change to this test.
const r17TooBigNext = "To bring in a file this big, split it into smaller files and import each one; to move a whole HOPS setup to another HOPS, use Settings › Backups: download a backup here and upload it there."

// A file nested too deep and a Heimdall app in too many tags have endings of their own (review r17, R17-1):
// import_r18_test.go.

// The size refusal caught inside a converter (Homer, Dashy) ends the same way.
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
	for _, c := range []struct {
		name string
		file []byte
		want string
	}{
		{"Homer", []byte(homer.String()), placements},
		{"Dashy", []byte(dashy.String()), placements},
	} {
		_, router, _ := tablesInstall(t, "v2_basic.v31.json")
		code, res := newClient(t, router).importFile(c.file)
		t.Logf("IMPORT refusal (%s, too big): %v", c.name, res["error"])
		if code != 400 || res["error"] != c.want {
			t.Errorf("%s: got %d %v\nwant %q", c.name, code, res["error"], c.want)
		}
	}
}
