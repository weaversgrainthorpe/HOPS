package api

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The Import dialog's preview is a dry run (Task 144): the same reading and conversion as the import,
// nothing written (no config change, no backup), and its counts are the import's.
func TestImportPreviewIsADryRunWithTheImportsCounts(t *testing.T) {
	for _, tc := range []struct {
		file, kind string
		links      int
	}{
		{"homer-upstream.yml", "A Homer file", 2},
		{"dashy-sample.yml", "A Dashy file", 2},
		{"heimdall/heimdall-2.8.4-export.json", "A Heimdall export", 0},
		{"heimdall/heimdall-2.4.15-app.sqlite", "A Heimdall database (app.sqlite)", 0},
	} {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile("../converters/testdata/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			r, router, db := tablesInstall(t, "v2_basic.v31.json")
			// A file's pictures at other websites are "can't reach": no test contacts anything outside this computer.
			r.importFetch = func(context.Context, string, io.Writer) error {
				return &store.FetchFailed{Reason: "unreached", Detail: "no network in tests"}
			}
			c := newClient(t, router)
			before, backups := tablesDump(t, db), backupCount(t, c)
			code, prev := c.importFileWith(data, map[string]string{"preview": "true"})
			if code != 200 {
				t.Fatalf("preview: %d %v", code, prev)
			}
			if tablesDump(t, db) != before || backupCount(t, c) != backups {
				t.Fatal("the preview wrote something")
			}
			if prev["kind"] != tc.kind {
				t.Errorf("kind %v, want %q", prev["kind"], tc.kind)
			}
			pc := prev["counts"].(map[string]any)
			if pc["links"] != float64(tc.links) || pc["tiles"].(float64) == 0 {
				t.Errorf("preview counts %v", pc)
			}
			if notes, _ := prev["notCarried"].([]any); len(notes) == 0 {
				t.Error("the preview lists nothing left out")
			}
			// The real import, with the same file.
			code, res := c.importFileWith(data, map[string]string{"choices": `["add"]`, "targets": `[""]`})
			if code != 200 {
				t.Fatalf("import: %d %v", code, res)
			}
			// The import also lists the pictures at other sites it couldn't copy in and removed (Task 195:
			// here every outside picture "can't be reached"); the preview fetches nothing, so it can't. Each tile whose
			// outside icon was removed has HOPS's plain icon: the import counts it there instead, never lost.
			removedIcons := 0
			for _, l := range res["notCarried"].([]any) {
				s, _ := l.(string)
				if m := copiedNotRe.FindStringSubmatch(s); m != nil {
					removedIcons, _ = strconv.Atoi(m[1])
				}
			}
			var want store.ImportCounts
			pj, _ := json.Marshal(pc)
			if err := json.Unmarshal(pj, &want); err != nil {
				t.Fatal(err)
			}
			var got store.ImportCounts
			rj, _ := json.Marshal(res["counts"])
			if err := json.Unmarshal(rj, &got); err != nil {
				t.Fatal(err)
			}
			moved := want.OtherIcons - got.OtherIcons
			want.OtherIcons -= moved
			want.Generic += moved
			if got != want || (moved > 0) != (removedIcons > 0) {
				t.Errorf("preview counts %v, import counts %v (%d icons removed, %d counted as plain)", pc, res["counts"],
					removedIcons, moved)
			}
			// The preview's one list ends with the notes that need nothing, which the result keeps under Nothing to do
			// (review 3.6c list r15, R15-1).
			both := append(append([]any{}, withoutCopyLines(res["notCarried"]).([]any)...), res["notCarriedNothingToDo"].([]any)...)
			if !reflect.DeepEqual(prev["notCarried"], both) {
				t.Errorf("preview notes %q != import notes %q / %q", prev["notCarried"], res["notCarried"], res["notCarriedNothingToDo"])
			}
			// And what was stored has those counts.
			_, trees, err := store.ReadAll(context.Background(), db)
			if err != nil {
				t.Fatal(err)
			}
			var stored store.ImportCounts
			d := trees[len(trees)-1].Dashboard
			stored.Add(d)
			// The Links folder has an id of its own once stored: its tiles are the links.
			d.Walk(func(_ *store.Tab, folders []*store.Item, it *store.Item) {
				if it.Kind != store.KindFolder && len(folders) == 1 && folders[0].Name == "Links" {
					stored.Links++
				}
			})
			if stored != got {
				t.Errorf("stored counts %+v != import counts %+v", stored, got)
			}
		})
	}
}

// copiedNotRe is the import's line for the pictures at other websites it couldn't copy in (phase 3.9 b6).
var copiedNotRe = regexp.MustCompile(`^HOPS couldn't copy (\d+) pictures? the file uses into HOPS .*removed`)

// withoutCopyLines leaves out an import result's lines about pictures it couldn't copy into HOPS.
func withoutCopyLines(v any) any {
	l, ok := v.([]any)
	if !ok {
		return v
	}
	out := []any{}
	for _, x := range l {
		s, _ := x.(string)
		if copiedNotRe.MatchString(s) || (strings.HasPrefix(s, "The icon of ") || strings.HasPrefix(s, "The background of ") || strings.HasPrefix(s, "And ")) && strings.Contains(s, "removed") {
			continue
		}
		out = append(out, x)
	}
	return out
}
