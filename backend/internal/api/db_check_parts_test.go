package api

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Task 178: the saved-data part of the check counts the dashboards, tabs,
// folders, tiles and notes it walks, and says how far it got when it stops.

func dataPart(t *testing.T, res database.CheckResult) database.CheckPart {
	t.Helper()
	for _, p := range res.Parts {
		if p.Part == database.PartData {
			return p
		}
	}
	t.Fatalf("no data part: %+v", res.Parts)
	return database.CheckPart{}
}

// countDoc counts the document independently of the check.
func countDoc(doc configdoc.Obj) database.DataCounts {
	var c database.DataCounts
	list, _ := doc["dashboards"].([]any)
	for _, x := range list {
		d, _ := x.(configdoc.Obj)
		c.Dashboards++
		tabs, _ := d["tabs"].([]any)
		c.Tabs += len(tabs)
	}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		switch {
		case n["kind"] == "folder":
			c.Folders++
		case n["kind"] == "tile" && n["type"] == "note":
			c.Notes++
		case n["kind"] == "tile":
			c.Tiles++
		}
		return true
	})
	return c
}

func TestDatabaseCheck_DataPartCountsWhatItWalked(t *testing.T) {
	r, _, db := setupTestRouterInDir(t, t.TempDir())
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	// One tile becomes a note, so notes are counted apart from the other tiles.
	var tile configdoc.Obj
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "tile" && tile == nil {
			tile = n
		}
		return true
	})
	if tile == nil {
		t.Fatal("the test document has no tile")
	}
	tile["type"] = "note"
	raw, _ := json.Marshal(doc)
	if _, err := db.Exec("UPDATE config SET data = ? WHERE id = 1", string(raw)); err != nil {
		t.Fatal(err)
	}
	want := countDoc(doc)
	if want.Dashboards == 0 || want.Tabs == 0 || want.Notes == 0 {
		t.Fatalf("the test document must have dashboards, tabs and a note: %+v", want)
	}
	res := r.backupManager.CheckDatabase(context.Background(), db, false, database.CheckByButton)
	got := dataPart(t, res).Counts
	if got == nil || got.Dashboards != want.Dashboards || got.DashboardsTotal != want.Dashboards || got.Tabs != want.Tabs ||
		got.Folders != want.Folders || got.Tiles != want.Tiles || got.Notes != want.Notes {
		t.Fatalf("counts %+v, want %+v", got, want)
	}
}

func TestDatabaseCheck_DataPartZeroDashboardsIsCountedAsZero(t *testing.T) {
	r, _, db := setupTestRouterInDir(t, t.TempDir())
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	doc["dashboards"] = []any{}
	raw, _ := json.Marshal(doc)
	if _, err := db.Exec("UPDATE config SET data = ? WHERE id = 1", string(raw)); err != nil {
		t.Fatal(err)
	}
	res := r.backupManager.CheckDatabase(context.Background(), db, false, database.CheckByButton)
	d := dataPart(t, res)
	if d.Counts == nil || d.Counts.Dashboards != 0 || d.Counts.DashboardsTotal != 0 {
		t.Fatalf("zero dashboards is said as 0, not left out: %+v %+v", d, d.Counts)
	}
}

func TestDatabaseCheck_DataPartUnreadableDocumentHasNoCounts(t *testing.T) {
	r, _, db := setupTestRouterInDir(t, t.TempDir())
	if _, err := db.Exec("UPDATE config SET data = 'not json' WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	res := r.backupManager.CheckDatabase(context.Background(), db, false, database.CheckByButton)
	if d := dataPart(t, res); d.Counts != nil || d.State != database.PartProblems {
		t.Fatalf("an unreadable document has a problem and no counts: %+v", d)
	}
}

// Stopped partway: the counts say how many dashboards were checked of how many.
func TestDatabaseCheck_DataStoppedPartwayKeepsHowFarItGot(t *testing.T) {
	r, _, db := setupTestRouterInDir(t, t.TempDir())
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	counts := &database.DataCounts{}
	ck := &docCheck{r: r, emit: func(database.CheckFinding) {}, dataDir: r.config.DataDir, pictures: map[string]string{}, counts: counts}
	if err := ck.run(ctx, doc, nil); err == nil {
		t.Fatal("a stopped check must say it didn't finish")
	}
	n := len(doc["dashboards"].([]any))
	if !counts.Read || counts.DashboardsTotal != n || counts.Dashboards != 0 {
		t.Fatalf("how far it got: %+v (of %d)", counts, n)
	}
}
