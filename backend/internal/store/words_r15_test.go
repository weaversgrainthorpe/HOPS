package store

import (
	"testing"
)

// Review 3.6c list r14, R14-2 (R6: never "item"; R29 2: the screen's own names): a folder's contents size, hidden
// while its tiles are each at their own size, is said in the folder dialog's words ("When open, its tiles are: Each at
// its own size", "Contents size"), in the upgrade list and in the save's list of dropped values.
func TestAFoldersContentsSizeIsSaidInTheDialogsWords(t *testing.T) {
	c := Change{Kind: ChangeHidden, Place: folderPlace, Field: "contentSize", Reason: reasonItemsOwnSize}
	got := pageLine(c)
	t.Logf("LINE hidden (a folder's contents size) [nothing to do]: %s", got)
	if want := `Dashboard "Home", tab "Apps": the folder "Tools" had its contents size saved, though it never showed (when open, its tiles are each at their own size), so it was removed. The folder looks exactly as before. Nothing to do.`; got != want {
		t.Errorf("upgrade line:\n got %q\nwant %q", got, want)
	}

	d := &Dashboard{Name: "Home", Tabs: []*Tab{{Name: "Apps", Items: []*Item{{Kind: KindFolder, Name: "Tools",
		Folder: &Folder{ItemSizing: "own", ContentSize: "large", Items: []*Item{{Kind: KindLink, Name: "Router", Link: &Link{}}}}}}}}}
	dropped := DropHidden(d)
	if len(dropped) != 1 {
		t.Fatalf("dropped %v", dropped)
	}
	if want := `the folder "Tools" on the "Apps" tab: its contents size (when open, its tiles are each at their own size)`; dropped[0].Plain() != want {
		t.Errorf("DropHidden:\n got %q\nwant %q", dropped[0].Plain(), want)
	}
}
