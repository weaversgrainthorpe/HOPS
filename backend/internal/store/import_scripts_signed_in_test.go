package store

import (
	"context"
	"strings"
	"testing"
)

// Task 5.A5b, pen test B7: an import never brings in a remote script tile that lets signed-out viewers run a script on
// a computer paired here. Every remote script tile an import keeps arrives for Only people signed in to HOPS, even from
// this HOPS's own export, and each one the file let anyone run is listed: what changed, nothing to do unless the admin
// wants to open it up again, and where.
func TestEveryImportedScriptTileArrivesForOnlyPeopleSignedIn(t *testing.T) {
	ctx := context.Background()
	from := created(t)
	mustExec(t, from, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('paired', 'Desk', x'00', 1, 1)`)
	script := func(id, name string, signedInOnly bool, at *Placement) *Item {
		return &Item{ID: id, Kind: KindScript, Name: name, Placement: at,
			Script: &Script{Computer: "paired", Action: "reboot", WhenClicked: "run", ShowOutput: true, SignedInOnly: signedInOnly}}
	}
	d := sample()
	d.Tabs[0].Items = append(d.Tabs[0].Items, script("s1", "Reboot", false, &Placement{X: 30, Y: 0}),
		script("s2", "Back up", true, &Placement{X: 34, Y: 0}))
	for _, it := range d.Tabs[0].Items {
		if it.Folder != nil {
			it.Folder.Items = append(it.Folder.Items, script("s3", "Clean up", false, nil))
		}
	}
	mustSave(t, from, d, 0)
	e, err := ExportFile(ctx, from, newPictures(t), ExportScope{}, exportAt)
	if err != nil {
		t.Fatal(err)
	}
	file := fileBytes(t, e.File)
	if !strings.Contains(string(file), `"signedInOnly":false`) {
		t.Fatalf("the export doesn't carry a tile anyone may run, so the test proves nothing: %s", file)
	}

	db, p := created(t), newPictures(t)
	mustExec(t, db, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('paired', 'Desk', x'00', 1, 1)`)
	pv, err := ImportFilePreview(ctx, db, file)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ImportFile(ctx, db, p, file, ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wantRows(t, db, `SELECT i.name || ' ' || s.signed_in_only FROM script_tiles s JOIN items i ON i.id = s.item_id ORDER BY i.name`,
		"Back up 1", "Clean up 1", "Reboot 1")

	const step = `. Nothing to do, unless you want anyone who can see the dashboard to run the script: then open the ` +
		`dashboard, click the pencil in the top bar, then the remote script tile's pencil, choose Anyone who can see this dashboard ` +
		`under Who can run it, and click Save`
	const why = ` for Only people signed in to HOPS under Who can run it, as every remote script tile an import brings in ` +
		`is, so signed-out viewers can't run the script`
	var changes []Change
	for _, c := range got.Changes {
		if c.Kind == ChangeScriptSignedInOnly {
			changes = append(changes, c)
		}
	}
	lookAt, nothing := ImportChangeLines(changes, "")
	want := []string{
		`Dashboard "Home", tab "One": the remote script tile "Clean up" in the folder "F" was brought in` + why + step + `.`,
		`Dashboard "Home", tab "One": the remote script tile "Reboot" was brought in` + why + step + `.`,
	}
	if len(lookAt) != 0 || strings.Join(nothing, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the import's lines: to look at %q; nothing to do:\n%s\nwant (nothing to do)\n%s", lookAt,
			strings.Join(nothing, "\n"), strings.Join(want, "\n"))
	}
	wantPreview := []string{
		`Dashboard "Home", tab "One": the remote script tile "Clean up" in the folder "F" will be brought in` + why + step + `.`,
		`Dashboard "Home", tab "One": the remote script tile "Reboot" will be brought in` + why + step + `.`,
	}
	if got := ImportPreviewLines(pv.ScriptsLeftOut); strings.Join(got, "\n") != strings.Join(wantPreview, "\n") {
		t.Fatalf("the preview's lines:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(wantPreview, "\n"))
	}

	// Two named alike read as one line, with the step said for both.
	two := []Change{changes[1], changes[1]}
	two[1].ID = "other"
	lines, _ := alikeLines(two)
	t.Logf("two named alike: %q", lines)
	if len(lines) != 1 || !strings.Contains(lines[0], "to run the scripts: then") ||
		!strings.Contains(lines[0], "under Who can run it") {
		t.Errorf("two named alike: %q", lines)
	}
}

// alikeLines is ImportChangeLines' two lists, as one.
func alikeLines(cs []Change) ([]string, bool) {
	lookAt, nothing := ImportChangeLines(cs, "")
	return append(lookAt, nothing...), len(lookAt) > 0
}
