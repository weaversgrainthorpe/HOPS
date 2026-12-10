package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Review 3.6e-h J4 (tenet 12, R29, R5): an old file's Delete that fails after its folder opened says it as every other
// step of the same row does: why, that the file is still there, what to check and the row's button, never "try again".
// A file in an old folder that is a link (to a NAS share, say) points at the folder the link points to, not the data
// folder. A leftover backup file's Delete says it the same way, with one lead through the api.
func TestAnOldFilesDeleteThatFailsSaysWhyAndWhereAsItsRowDoes(t *testing.T) {
	ctx := context.Background()
	const button = ", then click the bin button (Delete) on its row again"
	refused := func(string) error { return &fs.PathError{Op: "remove", Path: "x", Err: syscall.EACCES} }
	other := func(string) error { return &fs.PathError{Op: "remove", Path: "x", Err: syscall.EIO} }

	// In the data folder's own old icons folder: the data-folder sentence.
	f := newBackupFixture(t)
	putOld(t, f.dir, "icons/a.png", "a")
	f.s.SetHooks(BackupHooks{Remove: refused})
	if w := plainOf(f.s.DeleteOldFile(ctx, "icons/a.png")); w != "couldn't delete the file: HOPS wasn't allowed to delete it, "+
		"so the file is still there. "+plainerr.DataFolderCheckSentence+button {
		t.Errorf("refused, in the data folder: %q", w)
	}
	f.s.SetHooks(BackupHooks{Remove: other})
	if w := plainOf(f.s.DeleteOldFile(ctx, "icons/a.png")); w != "couldn't delete the file: HOPS couldn't delete it, so the "+
		"file is still there. "+plainerr.DataFolderCheckSentence+button {
		t.Errorf("failed, in the data folder: %q", w)
	}

	// In an old icons folder that is a link to another place: the folder that folder links to (review 3.6e-j L6).
	g := newBackupFixture(t)
	away := t.TempDir()
	putOld(t, away, "a.png", "a")
	if err := os.Symlink(away, filepath.Join(g.dir, "icons")); err != nil {
		t.Fatal(err)
	}
	g.s.SetHooks(BackupHooks{Remove: refused})
	if w := plainOf(g.s.DeleteOldFile(ctx, "icons/a.png")); w != "couldn't delete the file: HOPS wasn't allowed to delete it, "+
		"so the file is still there. Check that HOPS can use the folder that folder links to"+button {
		t.Errorf("refused, in a linked folder: %q", w)
	}
	if _, err := os.Stat(filepath.Join(away, "a.png")); err != nil {
		t.Fatalf("the file is gone: %v", err)
	}

	// A leftover backup file: the same pattern.
	h := newBackupFixture(t)
	stray := "hops-backup-2026-01-01_00-00-00Z_manual.db.gz"
	if err := os.MkdirAll(h.s.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.s.Dir(), stray), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.s.SetHooks(BackupHooks{Remove: refused})
	err := h.s.DeleteBackupFileWithNoRow(ctx, stray)
	if errors.Is(err, ErrNoLeftover) || errors.Is(err, ErrNotABackupName) {
		t.Fatalf("the stray file isn't a leftover here: %v", err)
	}
	if w := plainOf(err); w != "couldn't delete the file: HOPS wasn't allowed to delete it, so the file is still there. "+
		plainerr.DataFolderCheckSentence+button {
		t.Errorf("a leftover backup file: %q", w)
	}
}
