package store

import (
	"context"
	"strings"
	"testing"
)

// Owner rule F6 (2026-11-29: "helpers are new in 3.2 so will not need conversion"; convert.go): a script tile whose
// computer this HOPS hasn't paired is left out and listed, never a refusal of the whole import. Task 3.12 b9c: the
// same on this HOPS's own export ("format": "hops"), by the one rule (dropUnpairedScripts) the older file's import
// uses. Everything else imports, and the preview counts what the import brings in.
func TestImportHOPSExportLeavesOutAScriptTileWhoseComputerIsntPaired(t *testing.T) {
	ctx := context.Background()
	from := created(t)
	mustExec(t, from, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('gone', 'Old box', x'00', 1, 1)`)
	mustExec(t, from, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('paired', 'Desk', x'00', 1, 1)`)
	script := func(id, name, computer string, at *Placement) *Item {
		return &Item{ID: id, Kind: KindScript, Name: name, Placement: at,
			Script: &Script{Computer: computer, Action: "backup", WhenClicked: "run", ShowOutput: true, SignedInOnly: true}}
	}
	d := sample()
	d.Tabs[0].Items = append(d.Tabs[0].Items, script("s1", "Back up", "gone", &Placement{X: 30, Y: 0}),
		script("s2", "Reboot", "paired", &Placement{X: 34, Y: 0}))
	for _, it := range d.Tabs[0].Items {
		if it.Folder != nil { // one inside a folder too
			it.Folder.Items = append(it.Folder.Items, script("s3", "Clean up", "gone", nil))
		}
	}
	mustSave(t, from, d, 0)
	e, err := ExportFile(ctx, from, newPictures(t), ExportScope{}, exportAt)
	if err != nil {
		t.Fatal(err)
	}
	file := fileBytes(t, e.File)

	db, p := created(t), newPictures(t)
	mustExec(t, db, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('paired', 'Desk', x'00', 1, 1)`)
	whole, err := ImportFilePreview(ctx, created(t), file) // a HOPS where both computers are missing: two fewer
	if err != nil {
		t.Fatal(err)
	}
	pv, err := ImportFilePreview(ctx, db, file)
	if err != nil {
		t.Fatalf("the preview: %v", err)
	}
	if pv.Counts.Tiles+pv.Counts.Notes != whole.Counts.Tiles+whole.Counts.Notes+1 {
		t.Fatalf("the preview counts %+v here, %+v with no computer paired: want one more (the paired script tile)", pv.Counts, whole.Counts)
	}
	got, err := ImportFile(ctx, db, p, file, ImportOptions{})
	if err != nil {
		t.Fatalf("the import refused the whole file: %v", err)
	}
	if got.Counts != pv.Counts {
		t.Fatalf("the import brought in %+v, the preview counted %+v", got.Counts, pv.Counts)
	}
	wantRows(t, db, `SELECT i.name FROM script_tiles s JOIN items i ON i.id = s.item_id`, "Reboot")
	wantRows(t, db, `SELECT count(*) FROM link_tiles`, "3") // everything else imported: A, B and C
	var lines []string
	for _, c := range got.Changes {
		if c.Kind == ChangeScriptNoComputer {
			lines = append(lines, c.Words())
		}
	}
	want := []string{
		`Dashboard "Home", tab "One": the script tile "Clean up" in the folder "F" was removed, because the computer it ran its script on isn't paired with HOPS. To get it back: pair that computer again on Settings › Helpers, then add the script tile again`,
		`Dashboard "Home", tab "One": the script tile "Back up" was removed, because the computer it ran its script on isn't paired with HOPS. To get it back: pair that computer again on Settings › Helpers, then add the script tile again`,
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the import's lines:\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}

	// Every computer paired here: every script tile comes in, and nothing is said about them (as before b9c).
	all := created(t)
	mustExec(t, all, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('gone', 'Old box', x'00', 1, 1)`)
	mustExec(t, all, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('paired', 'Desk', x'00', 1, 1)`)
	every, err := ImportFile(ctx, all, newPictures(t), file, ImportOptions{})
	if err != nil {
		t.Fatalf("every computer paired: %v", err)
	}
	wantRows(t, all, `SELECT i.name FROM script_tiles s JOIN items i ON i.id = s.item_id ORDER BY i.name`, "Back up", "Clean up", "Reboot")
	for _, c := range every.Changes {
		if c.Kind == ChangeScriptNoComputer {
			t.Errorf("every computer paired, yet: %s", c.Words())
		}
	}
}
