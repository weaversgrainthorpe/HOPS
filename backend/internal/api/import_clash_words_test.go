package api

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.9 b13a: the clash rule moves a dashboard's name and address together ("Home (2)" at /home-2), whichever was
// taken. The preview's row says what it will be called and where, and why; the result's bracket says the real reason
// too; a clash with another dashboard in the file names what really clashed, never an address that was free. Phase 3.9
// b13f (3, 4): a HOPS page and a taken name are both said, with no "same number" after; a name that is one of yours
// is said as yours, never repeated as "taken by your dashboard" of the same name.
func TestImportClashWordsSayTheNameAddressAndRealReason(t *testing.T) {
	for _, c := range []struct {
		name, preview, result string
		path                  string
		at                    store.ImportPlaced
	}{
		{name: "address only, by yours", path: "/d1",
			at:      store.ImportPlaced{Name: "Fresh name (2)", Path: "/d1-2", ImportTaken: store.ImportTaken{PathTaken: true, PathTakenBy: "Home"}},
			preview: `/d1 is already taken by your dashboard "Home", so it will be "Fresh name (2)" at /d1-2.`,
			result:  ` (at /d1-2, because /d1 is already taken by your dashboard "Home"; its name has the same number)`},
		{name: "name only, by another in the file", path: "/beta",
			at:      store.ImportPlaced{Name: "Fresh name (2)", Path: "/beta-2", ImportTaken: store.ImportTaken{NameTaken: true, NameInFile: true}},
			preview: `"Fresh name" is already taken by another dashboard in the file, so it will be "Fresh name (2)" at /beta-2.`,
			result:  ` (at /beta-2, because "Fresh name" is already taken by another dashboard in the file; its address has the same number)`},
		{name: "address only, by another in the file", path: "/home",
			at:      store.ImportPlaced{Name: "Fresh name (2)", Path: "/home-2", ImportTaken: store.ImportTaken{PathTaken: true, PathInFile: true}},
			preview: `/home is already taken by another dashboard in the file, so it will be "Fresh name (2)" at /home-2.`,
			result:  ` (at /home-2, because /home is already taken by another dashboard in the file; its name has the same number)`},
		{name: "both, by one of yours", path: "/home",
			at: store.ImportPlaced{Name: "Fresh name (2)", Path: "/home-2", ImportTaken: store.ImportTaken{NameTaken: true, PathTaken: true,
				NameTakenBy: "Fresh name", PathTakenBy: "Fresh name"}},
			preview: `You already have a dashboard called "Fresh name" at /home, so it will be "Fresh name (2)" at /home-2.`,
			result:  ` (at /home-2, because you already have a dashboard called "Fresh name" at /home)`},
		{name: "name only, by yours", path: "/beta",
			at:      store.ImportPlaced{Name: "Fresh name (2)", Path: "/beta-2", ImportTaken: store.ImportTaken{NameTaken: true, NameTakenBy: "Fresh name"}},
			preview: `You already have a dashboard called "Fresh name", so it will be "Fresh name (2)" at /beta-2.`,
			result:  ` (at /beta-2, because you already have a dashboard called "Fresh name"; its address has the same number)`},
		{name: "both, by two of yours", path: "/home",
			at: store.ImportPlaced{Name: "Fresh name (2)", Path: "/home-2", ImportTaken: store.ImportTaken{NameTaken: true, PathTaken: true,
				NameTakenBy: "Fresh name", PathTakenBy: "Home"}},
			preview: `You already have a dashboard called "Fresh name", and /home is already taken by your dashboard "Home", so it will be "Fresh name (2)" at /home-2.`,
			result:  ` (at /home-2, because you already have a dashboard called "Fresh name", and /home is already taken by your dashboard "Home")`},
		{name: "name by yours, address in the file", path: "/home",
			at: store.ImportPlaced{Name: "Fresh name (2)", Path: "/home-2", ImportTaken: store.ImportTaken{NameTaken: true, PathTaken: true,
				NameTakenBy: "Fresh name", PathInFile: true}},
			preview: `You already have a dashboard called "Fresh name", and /home is already taken by another dashboard in the file, so it will be "Fresh name (2)" at /home-2.`,
			result:  ` (at /home-2, because you already have a dashboard called "Fresh name", and /home is already taken by another dashboard in the file)`},
		{name: "both, by another in the file", path: "/home",
			at: store.ImportPlaced{Name: "Fresh name (2)", Path: "/home-2", ImportTaken: store.ImportTaken{NameTaken: true, PathTaken: true,
				NameInFile: true, PathInFile: true}},
			preview: `"Fresh name" and /home are already taken by another dashboard in the file, so it will be "Fresh name (2)" at /home-2.`,
			result:  ` (at /home-2, because "Fresh name" and /home are already taken by another dashboard in the file)`},
		{name: "name in the file, address by yours", path: "/home",
			at: store.ImportPlaced{Name: "Fresh name (2)", Path: "/home-2", ImportTaken: store.ImportTaken{NameTaken: true, PathTaken: true,
				NameInFile: true, PathTakenBy: "Home"}},
			preview: `"Fresh name" is already taken by another dashboard in the file, and /home by your dashboard "Home", so it will be "Fresh name (2)" at /home-2.`,
			result:  ` (at /home-2, because "Fresh name" is already taken by another dashboard in the file, and /home by your dashboard "Home")`},
		{name: "a HOPS page", path: "/settings",
			at:      store.ImportPlaced{Name: "Fresh name (2)", Path: "/settings-2", ImportTaken: store.ImportTaken{Page: "/settings"}},
			preview: `/settings is one of HOPS's own pages, so it will be "Fresh name (2)" at /settings-2.`,
			result:  ` (at /settings-2, because /settings is one of HOPS's own pages; its name has the same number)`},
		{name: "a HOPS page, and the name by yours", path: "/settings",
			at: store.ImportPlaced{Name: "Fresh name (2)", Path: "/settings-2", ImportTaken: store.ImportTaken{Page: "/settings", NameTaken: true,
				NameTakenBy: "Fresh name"}},
			preview: `You already have a dashboard called "Fresh name", and /settings is one of HOPS's own pages, so it will be "Fresh name (2)" at /settings-2.`,
			result:  ` (at /settings-2, because you already have a dashboard called "Fresh name", and /settings is one of HOPS's own pages)`},
		{name: "a HOPS page, and the name in the file", path: "/settings",
			at: store.ImportPlaced{Name: "Fresh name (2)", Path: "/settings-2", ImportTaken: store.ImportTaken{Page: "/settings", NameTaken: true,
				NameInFile: true}},
			preview: `"Fresh name" is already taken by another dashboard in the file, and /settings is one of HOPS's own pages, so it will be "Fresh name (2)" at /settings-2.`,
			result:  ` (at /settings-2, because "Fresh name" is already taken by another dashboard in the file, and /settings is one of HOPS's own pages)`},
		{name: "one of HOPS's own files", path: "/robots.txt",
			at:      store.ImportPlaced{Name: "Fresh name (2)", Path: "/robots.txt-2", ImportTaken: store.ImportTaken{Page: "/robots.txt"}},
			preview: `/robots.txt is one of HOPS's own files, so it will be "Fresh name (2)" at /robots.txt-2.`,
			result:  ` (at /robots.txt-2, because /robots.txt is one of HOPS's own files; its name has the same number)`},
		// An address of several parts, made one (Task 5.A3c, owner 2026-12-20).
		{name: "several parts", path: "/home/media",
			at:      store.ImportPlaced{Name: "Fresh name", Path: "/home-media", ImportTaken: store.ImportTaken{Parts: true}},
			preview: `/home/media has a "/" in the middle, which HOPS can't open, so it will be "Fresh name" at /home-media.`,
			result:  ` (at /home-media, because /home/media has a "/" in the middle, which HOPS can't open)`},
		{name: "several parts, the one part by yours", path: "/home/media",
			at: store.ImportPlaced{Name: "Fresh name (2)", Path: "/home-media-2", ImportTaken: store.ImportTaken{Parts: true, PathTaken: true,
				PathTakenBy: "Home"}},
			preview: `/home/media has a "/" in the middle, which HOPS can't open, and /home-media is already taken by your dashboard "Home", so it will be "Fresh name (2)" at /home-media-2.`,
			result:  ` (at /home-media-2, because /home/media has a "/" in the middle, which HOPS can't open, and /home-media is already taken by your dashboard "Home"; its name has the same number)`},
		{name: "several parts, and the name by yours", path: "/home/media",
			at: store.ImportPlaced{Name: "Fresh name (2)", Path: "/home-media-2", ImportTaken: store.ImportTaken{Parts: true, NameTaken: true,
				NameTakenBy: "Fresh name"}},
			preview: `You already have a dashboard called "Fresh name", and /home/media has a "/" in the middle, which HOPS can't open, so it will be "Fresh name (2)" at /home-media-2.`,
			result:  ` (at /home-media-2, because you already have a dashboard called "Fresh name", and /home/media has a "/" in the middle, which HOPS can't open; its address has the same number)`},
	} {
		if got := addsAsWords("Fresh name", c.path, c.at); got != c.preview {
			t.Errorf("%s, the preview:\n got %q\nwant %q", c.name, got, c.preview)
		}
		d := store.DashboardImported{Name: c.at.Name, Path: c.at.Path, Usual: "Fresh name", UsualPath: c.path, ImportTaken: c.at.ImportTaken}
		if got := importedAtWords(d, false); got != c.result {
			t.Errorf("%s, the result:\n got %q\nwant %q", c.name, got, c.result)
		}
	}
	// Keep both: the name is taken by the choice itself, so only a taken address is said.
	d := store.DashboardImported{Name: "Home (2)", Path: "/d1-2", Usual: "Home", UsualPath: "/d1",
		ImportTaken: store.ImportTaken{NameTaken: true, PathTaken: true, NameTakenBy: "Home", PathTakenBy: "Home"}}
	if got, want := importedAtWords(d, true), ` (at /d1-2, because /d1 is already taken by your dashboard "Home")`; got != want {
		t.Errorf("keep both:\n got %q\nwant %q", got, want)
	}
	d.ImportTaken = store.ImportTaken{NameTaken: true, NameTakenBy: "Home"}
	if got, want := importedAtWords(d, true), ` (at /d1-2)`; got != want {
		t.Errorf("keep both, its address free:\n got %q\nwant %q", got, want)
	}
}

// Task 5.A3c (owner 2026-12-20): the file's icons with a colour of their own, which isn't kept, are said in one line
// from the reader's side: what it was, that nothing looks different, and that there is nothing to do.
func TestTheFilesIconColoursAreSaidOnce(t *testing.T) {
	for n, want := range map[int]string{
		1: "Icons: 1 icon in the file had a colour, which HOPS showed only in its icon picker, never on a tile, so the " +
			"colour wasn't kept. Your tiles look the same. Nothing to do.",
		3: "Icons: 3 icons in the file had a colour, which HOPS showed only in its icon picker, never on a tile, so the " +
			"colours weren't kept. Your tiles look the same. Nothing to do.",
	} {
		if got := iconColoursWords(n); got != want {
			t.Errorf("%d: %q\nwant %q", n, got, want)
		}
	}
}
