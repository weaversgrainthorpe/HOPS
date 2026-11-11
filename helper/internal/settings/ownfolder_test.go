package settings

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The helper's own settings folder (or anything inside it) is never the
// HOPS actions folder: uninstall removes that folder's files.
func TestSetFolderRefusesTheHelpersOwnFolder(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "hops-helper")
	st, err := Open(filepath.Join(cfg, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(cfg, "scripts"), 0o755)
	link := filepath.Join(t.TempDir(), "via-link")
	os.Symlink(cfg, link)
	for _, bad := range []string{cfg, cfg + "/", filepath.Join(cfg, "scripts"), filepath.Join(link, "scripts")} {
		err := st.SetFolder(bad)
		if !errors.Is(err, ErrOwnFolder) {
			t.Errorf("SetFolder(%s) = %v, want ErrOwnFolder", bad, err)
		}
		if st.Folder() != "" {
			t.Errorf("%s was saved", bad)
		}
	}
	if ErrOwnFolder.Error() != "That's the helper's own settings folder — choose another." {
		t.Errorf("text %q", ErrOwnFolder)
	}
	ok := filepath.Join(filepath.Dir(cfg), "hops-helper-scripts") // a sibling with a longer name
	if err := st.SetFolder(ok); err != nil {
		t.Errorf("SetFolder(%s) = %v", ok, err)
	}
}

func TestPathWithin(t *testing.T) {
	for _, c := range []struct {
		goos, child, parent string
		want                bool
	}{
		{"linux", "/home/jo/.config/hops-helper", "/home/jo/.config/hops-helper", true},
		{"linux", "/home/jo/.config/hops-helper/a/b", "/home/jo/.config/hops-helper", true},
		{"linux", "/home/jo/.config/hops-helper-2", "/home/jo/.config/hops-helper", false},
		{"linux", "/home/jo/.config/Hops-Helper", "/home/jo/.config/hops-helper", false},
		{"windows", `C:\Users\Jo\AppData\Roaming\HOPS-Helper\Actions`, `c:\users\jo\appdata\roaming\hops-helper`, true},
		{"windows", `C:\Users\Jo\AppData\Roaming\hops-helper`, `C:\Users\Jo\AppData\Roaming\hops-helper\`, true},
		{"windows", `C:\Users\Jo\Documents\HOPS actions`, `C:\Users\Jo\AppData\Roaming\hops-helper`, false},
		{"darwin", "/library/logs/hops helper", "/Library/Logs/HOPS helper", true},
		{"darwin", "/Users/jo/HOPS actions", "/Library/Logs/HOPS helper", false},
	} {
		if got := PathWithin(c.goos, c.child, c.parent); got != c.want {
			t.Errorf("PathWithin(%s, %s, %s) = %v", c.goos, c.child, c.parent, got)
		}
	}
}
