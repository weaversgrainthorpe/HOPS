package settings

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// On this system links in a path are followed, and a folder needn't exist.
func TestPathWithinFollowsLinks(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "hops-helper")
	os.MkdirAll(filepath.Join(cfg, "scripts"), 0o755)
	link := filepath.Join(t.TempDir(), "via-link")
	os.Symlink(cfg, link)
	for _, in := range []string{cfg, cfg + "/", filepath.Join(cfg, "scripts"), filepath.Join(link, "scripts")} {
		if !PathWithin(runtime.GOOS, in, cfg) {
			t.Errorf("%s isn't seen as inside %s", in, cfg)
		}
	}
	if beside := cfg + "-scripts"; PathWithin(runtime.GOOS, beside, cfg) {
		t.Errorf("%s seen as inside %s", beside, cfg)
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
