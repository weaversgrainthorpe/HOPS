package status

import (
	"context"
	"database/sql"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// putTodaysSettings gives the tiles of doc, a test's document saved through the conversion, the settings no released
// HOPS had, which the conversion therefore doesn't read (Task 9.02, A02-8): each is saved as the editor saves it.
func putTodaysSettings(t *testing.T, db *sql.DB, doc configdoc.Obj) {
	t.Helper()
	ctx := context.Background()
	nodes := map[string]configdoc.Obj{}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case configdoc.Obj:
			if id, _ := x["id"].(string); id != "" && todaysOnly(x) {
				nodes[id] = x
			}
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(doc)
	if len(nodes) == 0 {
		return
	}
	if _, err := db.Exec(`INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('h', 'Computer', x'00', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	index, err := store.Index(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range index {
		tree, err := store.Assemble(ctx, db, e.ID)
		if err != nil {
			t.Fatal(err)
		}
		tree.Dashboard.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
			if n := nodes[it.ID]; n != nil {
				it.Kind, it.Link = store.KindScript, nil
				it.Script = &store.Script{Computer: "h", Action: "a", WhenClicked: "run", ShowOutput: true, SignedInOnly: true}
			}
		})
		if _, err := store.SaveDashboard(ctx, db, tree.Dashboard, e.Revision); err != nil {
			t.Fatalf("test set-up: saving %s: %v", e.ID, err)
		}
	}
}

func todaysOnly(n configdoc.Obj) bool { return n["type"] == "sshScript" }
