package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Phase 3.6e MUST (review 3.6c list L2): every place a line of the upgrade's report sends the reader to on Settings ›
// Backups is there. For each line that names such a place, its situation is built (the file the line is about, where
// the producer says it is) and the list that place is answered from holds it. A line naming a place on Settings ›
// Backups that this test doesn't know fails it, so a new one can't promise a list that isn't there.

// The places a line can name on Settings › Backups, as the lines word them.
var (
	placeOldFiles      = `under "` + OldFilesHeading + `"`
	placeLeftoverPics  = "click Delete leftover pictures"
	placeLeftoverFiles = "lists it below your backups, as a file that isn't in the list"
)

// placeBackupRows: a backup's own row in the backups list (its time, its pin, Delete, Restore): the line is about that
// backup, so its row is there.
var placeBackupRows = []string{"on Settings › Backups, click ", "Settings › Backups shows", "on Settings › Backups.",
	"Settings › Backups, click its pin"}

func namesABackupRow(w string) bool {
	for _, p := range placeBackupRows {
		if strings.Contains(w, p) {
			return true
		}
	}
	return false
}

// linePlaceCases are everyLine's lines, plus the forms of a line about an old file that its producers make and
// everyLine's one fixture per kind doesn't show (an earlier copy in pictures/, a temporary copy, a whole folder).
func linePlaceCases() []struct {
	name string
	c    Change
} {
	out := append([]struct {
		name string
		c    Change
	}{}, everyLine...)
	sha := strings.Repeat("ef", 32)
	for _, c := range []struct {
		name string
		c    Change
	}{
		{"old-file-not-removed (an earlier copy)", Change{Kind: ChangeOldFileNotRemoved, Old: newPicturesDir + "/" + sha + ".png"}},
		{"old-file-not-removed (the attic)", Change{Kind: ChangeOldFileNotRemoved, Old: "attic/icons/" + sha}},
		{"old-file-not-removed (an added backup's picture)", Change{Kind: ChangeOldFileNotRemoved, Old: "backups/.images/b/icons/a.png"}},
		{"old-file-not-removed (the notices)", Change{Kind: ChangeOldFileNotRemoved, Old: "backups/.notices.json"}},
		{"old-file-not-removed (a record)", Change{Kind: ChangeOldFileNotRemoved, Old: "backups/b.db.images.json"}},
		{"old-file-not-removed (the backgrounds list)", Change{Kind: ChangeOldFileNotRemoved, Old: oldBackgroundsList}},
		{"copy-unchecked (an added backup's picture, copy missing)", Change{Kind: ChangeCopyUnchecked, Old: "backups/.images/b/icons/a.png", Reason: reasonCopyMissing}},
		{"copy-unchecked (attic, unsure)", Change{Kind: ChangeCopyUnchecked, Old: "attic/icons/" + sha, Reason: reasonUnsure}},
	} {
		out = append(out, c)
	}
	return out
}

func TestEveryPlaceALineNamesOnSettingsBackupsIsThere(t *testing.T) {
	ctx := context.Background()
	checked := 0
	for _, lc := range linePlaceCases() {
		w := shownLine(lc.c)
		if !strings.Contains(w, "Settings › Backups") {
			continue
		}
		t.Run(lc.name, func(t *testing.T) {
			f := newBackupFixture(t)
			rel := textOf(lc.c.Old)
			switch {
			case strings.Contains(w, placeOldFiles):
				putOld(t, f.dir, rel, "x")
				list, err := f.s.OldFiles(ctx)
				if err != nil {
					t.Fatal(err)
				}
				for _, o := range list {
					if o.Path == rel {
						checked++
						return
					}
				}
				t.Fatalf("the line says %q is listed under %q; the list is %q", rel, OldFilesHeading, oldPaths(list))
			case strings.Contains(w, placeLeftoverPics):
				putOld(t, f.dir, rel, "x")
				list, err := f.s.List(ctx)
				if err != nil {
					t.Fatal(err)
				}
				for _, p := range list.PictureFiles {
					if newPicturesDir+"/"+p.Name == rel {
						checked++
						return
					}
				}
				t.Fatalf("the line sends the reader to Delete leftover pictures for %q; the leftover pictures are %+v", rel, list.PictureFiles)
			case strings.Contains(w, placeLeftoverFiles) || strings.Contains(w, "lists them below your backups"):
				if err := os.MkdirAll(f.s.Dir(), 0o755); err != nil {
					t.Fatal(err)
				}
				name := "hops-backup-2024-01-02_03-04-05_manual.db"
				if err := os.WriteFile(filepath.Join(f.s.Dir(), name), nil, 0o600); err != nil {
					t.Fatal(err)
				}
				list, err := f.s.List(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if len(list.FilesWithNoRow) != 1 || list.FilesWithNoRow[0].Name != name {
					t.Fatalf("an empty backup file isn't listed below the backups: %+v", list.FilesWithNoRow)
				}
				checked++
			case namesABackupRow(w):
				checked++ // a backup's own row: the line names the backup by its time, as its row shows it
			default:
				t.Fatalf("the line names a place on Settings › Backups this test doesn't know: %q", w)
			}
		})
	}
	if checked < 15 {
		t.Fatalf("only %d lines checked: the cases no longer reach the lines that name a place", checked)
	}
}
