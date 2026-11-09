package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hops-helper", "settings.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}

func TestOpenMissingIsEmpty(t *testing.T) {
	s, path := open(t)
	if s.Folder() != "" || s.Problem() != "" {
		t.Errorf("folder %q problem %q", s.Folder(), s.Problem())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("opening wrote a file: %v", err)
	}
}

func TestSettingsAtomicWrite(t *testing.T) {
	s, path := open(t)
	if s.Linked() {
		t.Fatal("an empty store says it is linked")
	}
	if err := s.SetFolder("/home/x/HOPS actions"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLink("http://hops.example.lan:8080", "h1", "s3cret"); err != nil {
		t.Fatal(err)
	}
	if !s.Linked() {
		t.Error("not linked after SetLink")
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f map[string]string
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"hops": "http://hops.example.lan:8080", "helperId": "h1", "secret": "s3cret", "folder": "/home/x/HOPS actions"}
	if len(f) != len(want) {
		t.Errorf("file = %s", raw)
	}
	for k, v := range want {
		if f[k] != v {
			t.Errorf("file %s = %q, want %q", k, f[k], v)
		}
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v, want 0600", fi.Mode().Perm())
		}
	}
	// No temporary files are left beside it.
	ents, _ := os.ReadDir(filepath.Dir(path))
	if len(ents) != 1 {
		t.Errorf("folder holds %d entries, want just settings.json", len(ents))
	}

	// A write that fails leaves the old file whole, and the store unchanged.
	if runtime.GOOS != "windows" && os.Getuid() != 0 {
		dir := filepath.Dir(path)
		os.Chmod(dir, 0o500)
		defer os.Chmod(dir, 0o700)
		if err := s.SetFolder("/elsewhere"); err == nil {
			t.Fatal("a write into a read-only folder succeeded")
		}
		if err := s.SetLink("http://other.example.lan", "h2", "x"); err == nil {
			t.Fatal("a link write into a read-only folder succeeded")
		}
		if got := s.Get(); got.Folder != "/home/x/HOPS actions" || got.HelperID != "h1" {
			t.Errorf("store changed to %+v after a failed write", got)
		}
		after, _ := os.ReadFile(path)
		if string(after) != string(raw) {
			t.Error("the old file changed after a failed write")
		}
	}

	// A new store reads it all back.
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.Get(); got != (Settings{HOPS: "http://hops.example.lan:8080", HelperID: "h1", Secret: "s3cret", Folder: "/home/x/HOPS actions"}) || !s2.Linked() {
		t.Errorf("reopened store = %+v", got)
	}
}

func TestSetLinkNeedsEveryPart(t *testing.T) {
	s, path := open(t)
	for _, c := range [][3]string{{"", "h", "s"}, {"http://hops.example.lan", "", "s"}, {"http://hops.example.lan", "h", ""}} {
		if err := s.SetLink(c[0], c[1], c[2]); err == nil {
			t.Errorf("SetLink%q accepted", c)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a refused link wrote the file")
	}
}

// A settings file from the version-1 helper (folder plus browser
// connections) keeps its folder and is simply not linked.
func TestVersion1FileKeepsFolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte(`{"folder":"/home/x/HOPS actions","connections":[{"origin":"http://hops.example.lan"}]}`), 0o600)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Folder() != "/home/x/HOPS actions" || s.Linked() || s.Problem() != "" {
		t.Errorf("folder %q linked %v problem %q", s.Folder(), s.Linked(), s.Problem())
	}
}

func TestCorruptFileIsKeptAndReported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte("{not json"), 0o600)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Problem() == "" {
		t.Error("a corrupt file was dropped silently")
	}
	matches, _ := filepath.Glob(path + ".unreadable-*")
	if len(matches) != 1 {
		t.Fatalf("old file not kept aside: %v", matches)
	}
	if b, _ := os.ReadFile(matches[0]); string(b) != "{not json" {
		t.Error("kept copy differs")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("corrupt file still in place")
	}
}

func TestProblemClearedOnLink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte("{not json"), 0o600)
	s, _ := Open(path)
	if s.Problem() == "" {
		t.Fatal("no problem")
	}
	s.SetLink("http://hops.example.lan", "h1", "s")
	if s.Problem() != "" {
		t.Error("problem still reported after linking again")
	}
}
