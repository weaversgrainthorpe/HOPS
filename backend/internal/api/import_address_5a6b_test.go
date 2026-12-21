package api

import (
	"context"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 5.A6b (O1): a Homer or Dashy dashboard's address comes from its own name, by the rule a new dashboard made on
// screen from that name gets (configdoc.AddressFromName), never /home. So on a HOPS that already has /home, "Messy lab"
// arrives as "Messy lab" at /messy-lab, not "Messy lab (2)" at /home-2; and the preview, the result and the dashboard
// say the same address. An address already in use takes the import's one clash rule ("Messy lab (2)" at /messy-lab-2).
func TestImportHomerAndDashyAddressFromTheirName(t *testing.T) {
	files := []struct{ format, name, path, file string }{
		{"Homer", "Messy lab", "/messy-lab", "title: \"Messy lab\"\nservices:\n  - name: Apps\n    items:\n      - name: Router\n        url: http://192.168.1.1\n"},
		// Task 5.A6c: an accented name folds as the New dashboard dialog folds it (configdoc.AddressLetterFolds).
		{"Homer (accented)", "Café", "/cafe", "title: \"Café\"\nservices:\n  - name: Apps\n    items:\n      - name: Router\n        url: http://192.168.1.1\n"},
		{"Dashy", "Messy Dashy", "/messy-dashy", "pageInfo:\n  title: Messy Dashy\nsections:\n  - name: Apps\n    items:\n      - title: Router\n        url: http://192.168.1.1\n"},
	}
	for _, f := range files {
		for _, here := range []struct {
			what       string
			dashboards [][2]string // name, address of the dashboards already here
			name, path string      // where the file's dashboard should arrive
			addsAs     string      // the preview's words, "" when it keeps its own name and address
		}{
			{"an empty HOPS", nil, f.name, f.path, ""},
			{"a HOPS that already has /home", [][2]string{{"Home", "/home"}, {"Lab", "/home-2"}}, f.name, f.path, ""},
			{"a HOPS whose dashboard is at its address", [][2]string{{"Other", f.path}}, f.name + " (2)", f.path + "-2",
				f.path + ` is already taken by your dashboard "Other"`},
		} {
			t.Run(f.format+" into "+here.what, func(t *testing.T) {
				_, h, db := setupTestRouterInDir(t, t.TempDir())
				c := newClient(t, h)
				for _, d := range here.dashboards {
					if code, resp := c.do("POST", "/api/dashboards", map[string]any{"name": d[0], "path": d[1]}); code != 200 {
						t.Fatalf("create %v: %d %v", d, code, resp)
					}
				}
				file := []byte(f.file)
				code, prev := c.importFileWith(file, map[string]string{"preview": "true"})
				if code != 200 {
					t.Fatalf("preview: %d %v", code, prev)
				}
				rows := srcList(prev["dashboards"])
				if len(rows) != 1 {
					t.Fatalf("preview rows %v, want 1", rows)
				}
				row := srcMap(rows[0])
				if got := srcText(row["path"]); got != f.path {
					t.Errorf("the preview's address is %q, want %q (from the name %q)", got, f.path, f.name)
				}
				adds := srcText(row["addsAs"])
				if here.addsAs == "" && adds != "" {
					t.Errorf("the preview says %q, want it to keep its own name and address", adds)
				}
				if here.addsAs != "" && (!strings.Contains(adds, here.addsAs) || !strings.Contains(adds, here.path)) {
					t.Errorf("the preview says %q, want it to say %q and %s", adds, here.addsAs, here.path)
				}

				res := importWith(t, c, file)
				msg := srcText(res["message"])
				if !strings.Contains(msg, `"`+here.name+`"`) {
					t.Errorf("the result says %q, want it to name %q", msg, here.name)
				}
				if here.addsAs == "" && strings.Contains(msg, " (at ") {
					t.Errorf("the result says %q, want no other address", msg)
				}
				if here.addsAs != "" && !strings.Contains(msg, "(at "+here.path) {
					t.Errorf("the result says %q, want it to say it is at %s", msg, here.path)
				}

				index, err := store.Index(context.Background(), db)
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, e := range index {
					if e.Name == here.name {
						found = true
						if e.Path != here.path {
							t.Errorf("the dashboard %q is at %q, want %q", e.Name, e.Path, here.path)
						}
					}
				}
				if !found {
					t.Errorf("no dashboard %q here after the import: %v", here.name, index)
				}
			})
		}
	}
}
