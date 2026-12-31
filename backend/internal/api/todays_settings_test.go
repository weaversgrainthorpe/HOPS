package api

import (
	"database/sql"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// putTodaysSettings gives the dashboards of doc, a test's document in this HOPS's layout already saved through the
// conversion, the settings no released HOPS had, which the conversion therefore doesn't read (Task 9.02, A02-8): each
// is saved as the editor saves it (store.SaveDashboard), and the revision stays the document's.
func putTodaysSettings(t *testing.T, db *sql.DB, doc configdoc.Obj) {
	t.Helper()
	dashboards, _ := doc["dashboards"].([]any)
	for _, x := range dashboards {
		o, _ := x.(configdoc.Obj)
		id, _ := o["id"].(string)
		tree, err := store.Assemble(t.Context(), db, id)
		if err != nil {
			t.Fatalf("test set-up: reading %s: %v", id, err)
		}
		d, was := tree.Dashboard, tree.Dashboard.Revision
		d.NewItemSize, _ = o["newItemSize"].(string)
		d.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
			if n := nodeOf(o, it.ID); n != nil {
				todaysSettings(it, n)
			}
		})
		store.DropHidden(d) // as the save does first
		if _, err := store.SaveDashboard(t.Context(), db, d, was); err != nil {
			t.Fatalf("test set-up: saving %s: %v", id, err)
		}
		if _, err := db.Exec(`UPDATE dashboards SET revision = ? WHERE id = ?`, was, id); err != nil {
			t.Fatal(err)
		}
	}
}

// todaysSettings gives it what its node n in the document holds that no released HOPS wrote.
func todaysSettings(it *store.Item, n configdoc.Obj) {
	text := func(k string) string { s, _ := n[k].(string); return s }
	if n["type"] == "sshScript" {
		it.Kind, it.Link = store.KindScript, nil
		it.Script = &store.Script{Computer: text("computer"), Action: text("action"), ShowOutput: n["showOutput"] != false,
			WhenClicked: "run", SignedInOnly: n["signedInOnly"] != false}
		if m, ok := n["stopAfterMinutes"].(float64); ok {
			minutes := int(m)
			it.Script.StopAfterMinutes = &minutes
		}
	}
	if it.Note != nil {
		it.Note.Pin, it.Note.PinColor, it.Note.PinMetal = text("pin"), text("pinColor"), text("pinMetal")
		it.Note.PinAt, it.Note.Tape, it.Note.Tail, it.Note.Fold = text("notePinAt"), text("tape"), text("noteTail"), text("noteFold")
		it.Note.Droop = n["noteDroop"] == true
	}
	if it.Folder != nil {
		it.Folder.ItemSizing = text("itemSizing")
	}
	if sc, _ := n["statusCheck"].(configdoc.Obj); it.Link != nil && it.Link.StatusCheck {
		if f, ok := sc["timeoutSeconds"].(float64); ok {
			seconds := int(f)
			it.Link.TimeoutSeconds = &seconds
		}
		it.Link.MustContain, _ = sc["mustContain"].(string)
		codes, _ := sc["upCodes"].(string)
		parsed, _ := configdoc.ParseUpCodes(codes)
		for _, r := range parsed {
			it.Link.UpCodes = append(it.Link.UpCodes, store.CodeRange{From: r.Lo, To: r.Hi})
		}
	}
}

// nodeOf is the tile or folder id anywhere in v, or nil.
func nodeOf(v any, id string) configdoc.Obj {
	switch x := v.(type) {
	case configdoc.Obj:
		if x["id"] == id && x["kind"] != nil {
			return x
		}
		for _, e := range x {
			if n := nodeOf(e, id); n != nil {
				return n
			}
		}
	case []any:
		for _, e := range x {
			if n := nodeOf(e, id); n != nil {
				return n
			}
		}
	}
	return nil
}
