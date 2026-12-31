package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// When the "HOPS is updating" page is shown: only before a start-up step that can take noticeable time (a restore
// staged on Settings › Backups, data in an older form to convert, or a release change, whose safety backup comes
// first). A normal start never flashes it.
func TestSlowStepAhead(t *testing.T) {
	ctx := context.Background()
	// A normal start of converted data: the same release (any build of it), or a build with no release number.
	dir := startedInstall(t)
	for _, running := range []string{"3.2.0", "3.2.0-dev.12.0a1b2c3d", "dev"} {
		if step := slowStepAhead(ctx, dir, running); step != "" {
			t.Errorf("%s on data 3.2.0 last ran: %q, want no page", running, step)
		}
	}
	// A release change: the safety backup before the upgrade first.
	if step := slowStepAhead(ctx, dir, "3.3.0"); step != stepReleaseChange {
		t.Errorf("3.3.0 on data 3.2.0 last ran: %q", step)
	}
	// A restore staged on Settings › Backups.
	stageIn(t, dir, func(s *store.BackupService) string {
		m, err := s.Make(ctx, store.BackupByYou, "")
		if err != nil {
			t.Fatal(err)
		}
		return m.Backup.FileName
	})
	if step := slowStepAhead(ctx, dir, "3.2.0"); step != stepRestore {
		t.Errorf("a staged restore: %q", step)
	}
	// The same file once a start undid that restore and couldn't set it aside (R20-6): nothing slow, so no page.
	if err := os.WriteFile(restoreswap.RestoreJournalPath(store.LiveDBPath(dir)), []byte(`{"stageSha256":"00","state":"undone"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if step := slowStepAhead(ctx, dir, "3.2.0"); step != "" {
		t.Errorf("an undone restore still there: %q, want no page", step)
	}
	// Data in an older form: converted.
	old := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	if step := slowStepAhead(ctx, old, "3.2.0"); step != stepConvert {
		t.Errorf("older data: %q", step)
	}
	// A fresh install (no database yet): nothing to wait for.
	if step := slowStepAhead(ctx, t.TempDir(), "3.2.0"); step != "" {
		t.Errorf("a fresh install: %q", step)
	}
	// Data HOPS can't read: the start refuses at once, with no page first; and the look changes nothing.
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, "hops.db"), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if step := slowStepAhead(ctx, bad, "3.2.0"); step != "" {
		t.Errorf("unreadable data: %q", step)
	}
	if b, err := os.ReadFile(filepath.Join(bad, "hops.db")); err != nil || string(b) != "not a database" {
		t.Fatalf("the look changed the file: %q %v", b, err)
	}
}
