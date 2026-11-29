package store

import (
	"context"
	"database/sql"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Phase 2.4, controller's ruling NC1: each listing line is a typed fact row, worded when shown. Every line a
// conversion makes reads back to the same words (and Details), whatever its values' types.

// roundTrip stores changes as one notice's listing and reads them back as shown.
func roundTrip(t *testing.T, db *sql.DB, changes []Change) []NoticeItem {
	t.Helper()
	ctx := context.Background()
	mustExec(t, db, `DELETE FROM notices`)
	err := inTxAs(ctx, db, noticeFailed, func(q querier) error {
		_, err := raiseListing(ctx, q, upgradeNoticeKind, "3.2.0", oldNow, changes)
		return err
	})
	if err != nil {
		t.Fatalf("storing %d lines: %v", len(changes), err)
	}
	return listingLines(t, db)
}

func sameLines(t *testing.T, db *sql.DB, changes []Change) {
	t.Helper()
	got := roundTrip(t, db, changes)
	if len(got) != len(changes) {
		t.Fatalf("%d lines read back for %d", len(got), len(changes))
	}
	for i, c := range changes {
		if got[i].Subject != c.Words() {
			t.Errorf("line %d (%s) reads back as\n  %q\nwas\n  %q", i, c.Kind, got[i].Subject, c.Words())
		}
		if _, pair := c.Old.(map[string]any); !pair && got[i].Detail != c.Detail() {
			t.Errorf("line %d (%s) Details read back as %q, was %q", i, c.Kind, got[i].Detail, c.Detail())
		}
	}
}

// Every value type a line can hold reads back to the same words: text, whole and fractional numbers, yes/no, a
// most-per-page pair, a group, a picture kept inside the data, a long address.
func TestListingLinesReadBackTheSame(t *testing.T) {
	db := created(t)
	place := Place{Kind: KindLink, Name: "Plex", Dashboard: "Home", Tab: "Main", Folder: "Apps"}
	sameLines(t, db, []Change{
		{Kind: ChangeClamped, Place: place, ID: "l1", Field: "opacity", Old: 1.5, New: 1.0},
		{Kind: ChangeClamped, Place: place, Field: "interval", Old: 5, New: 30},
		{Kind: ChangeHidden, Place: Place{Kind: KindFolder, Name: "Apps", Dashboard: "Home", Tab: "Main"}, Field: "maxTiles",
			Reason: reasonInnerMaxTiles, Old: map[string]any{"cols": 2, "rows": nil}},
		{Kind: ChangeUnknownValue, Place: place, Field: "maxTiles", Old: map[string]any{"cols": 3, "rows": 4}},
		{Kind: ChangeUnknownField, Place: Place{Kind: PlaceDashboard, Dashboard: "Home"}, ID: "d1", Field: "futureKey",
			Old: map[string]any{"a": []any{1.0, 2.0}}},
		{Kind: ChangeUnknownValue, Place: place, Field: "noIcon", Old: true},
		{Kind: ChangePictureFromData, Place: place, Field: "iconUrl", Old: "data:image/png;base64,AAAA", New: "Plex"},
		{Kind: ChangeOutsideRemoved, Place: Place{Kind: PlaceTab, Dashboard: "Home", Tab: "Main", Part: PartBackground},
			Field: "value", Old: "https://pics.example.com/" + strings.Repeat("a", 2000) + ".jpg", Reason: reasonBehind},
		{Kind: ChangeLeftovers, Count: 12},
		{Kind: ChangeSettingDefault, Field: "upload.max_bytes_icon", Old: "8388608", New: "2097152"},
		{Kind: ChangeListOutsideRemoved, Field: "icons", Old: "Outside", New: "https://fail.example.com/o.png", Reason: "site-error"},
		{Kind: ChangeOldFileNotRemoved, Old: "attic/icons/x", Field: "permission denied"},
		{Kind: ChangeSpaceNotGivenBack, Reason: reasonDiskFull, Field: "database or disk is full"},
	})
	// Nothing stored is a sentence or JSON.
	if n := count(t, db, `SELECT count(*) FROM upgrade_changes WHERE old_value LIKE '{%' OR new_value LIKE '{%'
  OR old_value LIKE '[%' OR old_value LIKE 'data:%'`); n != 0 {
		t.Fatalf("%d values stored as JSON or picture data", n)
	}
	if n := count(t, db, `SELECT count(*) FROM notice_items`); n != 0 {
		t.Fatalf("%d sentences stored", n)
	}
	if n := count(t, db, `SELECT max(length(old_value)) FROM upgrade_changes`); n > maxValueRunes {
		t.Fatalf("a value of %d characters stored", n)
	}
}

// Every line a real conversion makes (each fixture document, each released schema's old tables) reads back to
// the same words.
func TestListingLinesOfEveryConversionReadBack(t *testing.T) {
	db := created(t)
	for _, name := range convertFixtures {
		got, err := convertInto(t, created(t), rawFixture(t, name), nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Run(filepath.Base(name), func(t *testing.T) { sameLines(t, db, got.conv.Changes) })
	}
	for _, r := range releases {
		t.Run(r.file, func(t *testing.T) {
			out := mustUpgradeOld(t, oldDB(t, r.file, adminRow, `DELETE FROM users`), r.form)
			sameLines(t, db, out.Changes)
		})
	}
}

// Every reason a listing line can carry is in the one list its CHECK is made from: a reason constant missing
// from it would be refused when the upgrade writes its listing.
func TestEveryReasonIsListed(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	reasons := ChangeReasons()
	found := 0
	for _, p := range pkgs {
		for _, f := range p.Files {
			ast.Inspect(f, func(n ast.Node) bool {
				vs, ok := n.(*ast.ValueSpec)
				if !ok {
					return true
				}
				for i, id := range vs.Names {
					if !strings.HasPrefix(id.Name, "reason") || len(id.Name) < 7 || id.Name[6] < 'A' || id.Name[6] > 'Z' || i >= len(vs.Values) {
						continue
					}
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					v, _ := strconv.Unquote(lit.Value)
					found++
					if !slices.Contains(reasons, v) {
						t.Errorf("%s (%q) isn't in ChangeReasons", id.Name, v)
					}
				}
				return true
			})
		}
	}
	if found < 80 {
		t.Fatalf("GUARD COULDN'T CHECK: found only %d reason constants", found)
	}
}

// A restore carries the live upgrade listing (a notice about the install) with every line, and the backup's own
// listing goes with its notice (phase 2.4, NC1: the lines go with their notice wherever it goes).
func TestARestoreCarriesTheListingsLines(t *testing.T) {
	dir := t.TempDir()
	f := newCarryFilesIn(t, dir)
	live := openFile(t, f.live, "_pragma=foreign_keys(1)")
	lines := []Change{{Kind: ChangeLeftovers, Count: 3}, {Kind: ChangeSettingDefault, Field: "upload.max_bytes_icon",
		Old: "8388608", New: "2097152"}}
	if err := inTxAs(context.Background(), live, noticeFailed, func(q querier) error {
		_, err := raiseListing(context.Background(), q, upgradeNoticeKind, "3.2.0", oldNow, lines)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	closeDB(t, live)
	staged := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	if err := inTxAs(context.Background(), staged, noticeFailed, func(q querier) error {
		_, err := raiseListing(context.Background(), q, upgradeNoticeKind, "3.1.9", oldNow, []Change{{Kind: ChangeScansCleared}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	closeDB(t, staged)
	mustCarry(t, f)
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	got := listingLines(t, db)
	if len(got) != 2 || got[0].Subject != lines[0].Words() || got[1].Subject != lines[1].Words() {
		t.Fatalf("%+v", got)
	}
	if n := count(t, db, `SELECT count(*) FROM upgrade_changes`); n != 2 {
		t.Fatalf("%d lines: the backup's own listing didn't go with its notice", n)
	}
}
