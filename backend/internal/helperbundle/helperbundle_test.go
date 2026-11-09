package helperbundle_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/weaversgrainthorpe/HOPS/internal/helperbundle"
	"github.com/weaversgrainthorpe/HOPS/internal/helperbundle/bundletest"
)

func TestLoadReady(t *testing.T) {
	b := helperbundle.Load(bundletest.MapFS("9.8.7", nil), "9.8.7")
	if b.State != helperbundle.Ready {
		t.Fatalf("state %v, problem %q", b.State, b.Problem)
	}
	if len(b.Files) != 5 {
		t.Fatalf("files %d, want 5", len(b.Files))
	}
	for i, tg := range helperbundle.Targets {
		f := b.Files[i]
		if f.OS != tg.OS || f.Arch != tg.Arch || f.Name != helperbundle.FileName("9.8.7", tg) {
			t.Errorf("file %d = %+v, want %v", i, f, tg)
		}
		rc, err := b.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(got)
		if hex.EncodeToString(sum[:]) != f.SHA256 || int64(len(got)) != f.Size {
			t.Errorf("%s: bytes don't match the manifest", f.Name)
		}
	}
	if _, ok := b.Find("hops-helper-9.8.7-linux-armv7"); !ok {
		t.Error("Find missed linux-armv7")
	}
	if _, ok := b.Find("../manifest.json"); ok {
		t.Error("Find found a name that isn't a download")
	}
}

func TestLoadAbsent(t *testing.T) {
	for name, fsys := range map[string]fstest.MapFS{
		"empty":       {},
		"placeholder": {".gitkeep": &fstest.MapFile{}},
	} {
		b := helperbundle.Load(fsys, "9.8.7")
		if b.State != helperbundle.Absent || b.Problem != helperbundle.NoBundleMessage {
			t.Errorf("%s: state %v problem %q, want Absent with the no-bundle message", name, b.State, b.Problem)
		}
	}
}

func TestLoadBroken(t *testing.T) {
	cases := map[string]struct {
		fsys fstest.MapFS
		want string
	}{
		"other version": {bundletest.MapFS("9.8.6", nil), `version "9.8.6", but this HOPS is version "9.8.7"`},
		"no manifest": {func() fstest.MapFS {
			m := bundletest.MapFS("9.8.7", nil)
			delete(m, "manifest.json")
			return m
		}(), "manifest.json is missing"},
		"damaged manifest": {func() fstest.MapFS {
			m := bundletest.MapFS("9.8.7", nil)
			m["manifest.json"] = &fstest.MapFile{Data: []byte("{")}
			return m
		}(), "damaged"},
		"missing file": {func() fstest.MapFS {
			m := bundletest.MapFS("9.8.7", nil)
			delete(m, "hops-helper-9.8.7-linux-arm64.gz")
			return m
		}(), "hops-helper-9.8.7-linux-arm64 is missing"},
	}
	for name, c := range cases {
		b := helperbundle.Load(c.fsys, "9.8.7")
		if b.State != helperbundle.Broken || !strings.Contains(b.Problem, c.want) {
			t.Errorf("%s: state %v problem %q, want Broken containing %q", name, b.State, b.Problem, c.want)
		}
	}
}

// A build without the bundle (go test, hops-testdev) compiles and says so.
func TestCurrentWithoutBundleIsAState(t *testing.T) {
	b := helperbundle.Current("9.8.7")
	if b.State == helperbundle.Ready {
		t.Skip("this tree holds a built bundle")
	}
	if b.Problem == "" {
		t.Errorf("state %v with no problem text", b.State)
	}
}
