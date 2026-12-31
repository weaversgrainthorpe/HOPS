package store

import (
	"testing"
)

// Review 3.6c list r14, R14-2 (R6: never "item"; R29 2: the screen's own names): a folder's contents size, hidden
// while its tiles are each at their own size, is said in the folder dialog's words ("When open, its tiles are: Each at
// its own size", "Contents size"), in the save's list of dropped values.
func TestAFoldersContentsSizeIsSaidInTheDialogsWords(t *testing.T) {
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
