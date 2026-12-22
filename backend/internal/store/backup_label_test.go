package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// Task 5.A8b, U2 (owner 2026-12-22: "yes to backup labels"): the backup before a change records the change it came
// before; a label that can't be written fails the backup, as any row that can't be; Add a backup from a file keeps it.

func TestTheBackupBeforeAChangeRecordsTheChange(t *testing.T) {
	f := newBackupFixture(t)
	b, err := f.s.MakeBeforeChange(context.Background(), `saving "My Lab"`)
	if err != nil {
		t.Fatal(err)
	}
	if b.BeforeChange != `saving "My Lab"` || b.Reason != backupBeforeSave {
		t.Fatalf("the backup: %+v", b)
	}
	list, err := ListBackups(context.Background(), f.db)
	if err != nil || len(list) != 1 || list[0].BeforeChange != `saving "My Lab"` {
		t.Fatalf("the list: %+v %v", list, err)
	}
}

// A label the database refuses fails the backup in the words of a backup whose details couldn't be recorded, and
// leaves no file behind.
func TestABackupLabelThatCantBeWrittenFailsTheBackup(t *testing.T) {
	f := newBackupFixture(t)
	_, err := f.s.MakeBeforeChange(context.Background(), strings.Repeat("x", BackupChangeMaxChars+1))
	var fl *Failure
	if !errors.As(err, &fl) || !strings.Contains(fl.Plain(), "couldn't record the backup's details") {
		t.Fatalf("the backup with a label too long: %v", err)
	}
	if got := backupFilesIn(t, f.s.Dir()); len(got) != 0 {
		t.Fatalf("files left: %v", got)
	}
	if n := count(t, f.db, `SELECT count(*) FROM backups`); n != 0 {
		t.Fatalf("%d rows", n)
	}
}

// Download a labelled backup, delete it, add the download back: it keeps its label.
func TestAnAddedBackupKeepsItsLabel(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b, err := f.s.MakeBeforeChange(ctx, `deleting the icon "router"`)
	if err != nil {
		t.Fatal(err)
	}
	raw := buildArchive(t, f, b.FileName)
	if _, err := f.s.Delete(ctx, b.FileName); err != nil {
		t.Fatal(err)
	}
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
	if err != nil {
		t.Fatalf("AddFromFile: %v (%s)", err, detailOf(err))
	}
	if added.Backup.Reason != backupAdded || added.Backup.BeforeChange != `deleting the icon "router"` {
		t.Fatalf("added: %+v", added.Backup)
	}
}

// An archive whose label HOPS could never have written (too long, or with a control character) is a changed archive.
func TestAnArchiveWithAnAlteredLabelIsRefused(t *testing.T) {
	for _, label := range []string{strings.Repeat("x", BackupChangeMaxChars+1), "saving \"A\"\x1b[31m"} {
		f := newBackupFixture(t)
		ctx := context.Background()
		b, err := f.s.MakeBeforeChange(ctx, `saving "A"`)
		if err != nil {
			t.Fatal(err)
		}
		entries := zipEntries(t, buildArchive(t, f, b.FileName))
		var man ArchiveManifest
		if err := json.Unmarshal(entries["manifest.json"], &man); err != nil {
			t.Fatal(err)
		}
		man.BeforeChange = label
		entries["manifest.json"], _ = json.Marshal(man)
		if _, err := f.s.Delete(ctx, b.FileName); err != nil {
			t.Fatal(err)
		}
		_, err = f.s.AddFromFile(ctx, bytes.NewReader(rezip(t, entries)), testLimits)
		var nu *NotUsableBackup
		if !errors.As(err, &nu) || nu.Why != archiveChanged {
			t.Fatalf("label %q: %v", label, err)
		}
	}
}
