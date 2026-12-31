// Package helperbundle holds the HOPS helper downloads that are built into the
// HOPS server binary (Jonathan's ruling, 2026-11-09: the helpers are downloaded
// from HOPS itself, by the install lines of Settings › HOPS helpers, never from GitHub).
//
// The build scripts (scripts/build-helper-bundle.sh, run by build.sh,
// build-rc.sh, deploy-local.sh and the release workflow) build the seven
// helpers with the same version string as HOPS, gzip each one (-9) into
// bundle/ and write bundle/manifest.json:
//
//	{"version":"3.2.0","files":[{"os":"linux","arch":"amd64",
//	  "file":"hops-helper-3.2.0-linux-amd64","size":123,"sha256":"<hex of the uncompressed bytes>"}, …]}
//
// bundle/ is git-ignored apart from its .gitkeep, so //go:embed always
// matches: a build without the helper build (go test, the e2e hops-testdev)
// simply has no bundle. That is a state the API reports ("This HOPS was built
// without the HOPS helper downloads."), never a compile error and never an
// empty list.
package helperbundle

import (
	"compress/gzip"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

//go:embed all:bundle
var embedded embed.FS

// NoBundleMessage is what HOPS says, wherever the downloads would be, when it
// was built without them.
const NoBundleMessage = "This HOPS was built without the HOPS helper downloads. To get them, install a released HOPS, or build HOPS with its " +
	"scripts/build.sh."

// BrokenMessage is what HOPS says there when its downloads are damaged or incomplete, whatever is wrong with them (Detail,
// for the log), as it does for its built-in icons.
const BrokenMessage = "The HOPS helper downloads in this HOPS are damaged or incomplete. Reinstall HOPS the way you installed it; if that " +
	"doesn't fix it, please report it in " + plainerr.ReportWhere + ". " + plainerr.LogsHaveReason + "."

// State is what this HOPS has to offer.
type State int

const (
	// Absent: built without the helper downloads (no manifest, no files).
	Absent State = iota
	// Broken: something is there but it can't be served as it is (Detail says why).
	Broken
	// Ready: the seven downloads, checked against the manifest.
	Ready
)

// File is one helper download, as the manifest describes it.
type File struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	Name   string `json:"file"`
	Size   int64  `json:"size"`   // uncompressed bytes
	SHA256 string `json:"sha256"` // hex SHA-256 of the uncompressed bytes
}

type manifest struct {
	Version string `json:"version"`
	Files   []File `json:"files"`
}

// Bundle is the loaded set of downloads.
type Bundle struct {
	State   State
	Problem string // for the reader: NoBundleMessage when Absent, BrokenMessage when Broken
	Detail  string // Broken: why, for the log
	Version string
	Files   []File // Ready only; in Targets order
	fsys    fs.FS
}

// Target is one platform there is a HOPS helper for.
type Target struct{ OS, Arch string }

// Targets are the seven helpers every bundle must hold (the same seven
// helper/scripts/build-release.sh builds). macOS has one per processor
// (no universal binary): install.sh picks by uname -m.
var Targets = []Target{
	{"windows", "amd64"},
	{"windows", "arm64"},
	{"linux", "amd64"},
	{"linux", "arm64"},
	{"linux", "armv7"},
	{"darwin", "amd64"},
	{"darwin", "arm64"},
}

// FileName is the download's name: hops-helper-<version>-<os>-<arch>[.exe].
func FileName(version string, t Target) string {
	ext := ""
	if t.OS == "windows" {
		ext = ".exe"
	}
	return "hops-helper-" + version + "-" + t.OS + "-" + t.Arch + ext
}

// Current is the bundle built into this binary (or, in a `-tags dev` build
// only, one read from a directory given with --helper-bundle), checked for
// HOPS version want.
func Current(want string) *Bundle {
	if fsys, ok := devSource(); ok {
		return Load(fsys, want)
	}
	sub, err := fs.Sub(embedded, "bundle")
	if err != nil {
		return broken("The HOPS helper downloads built into this HOPS can't be read: %v", err)
	}
	return Load(sub, want)
}

const manifestName = "manifest.json"

// Load reads and checks a bundle directory (manifest.json plus <file>.gz for
// each file). want is this HOPS's version: a bundle for another version is
// Broken, never served as if it were this one's.
func Load(fsys fs.FS, want string) *Bundle {
	raw, err := fs.ReadFile(fsys, manifestName)
	if errors.Is(err, fs.ErrNotExist) {
		// Nothing but the placeholder: built without the downloads. Anything
		// else without a manifest is a half-made bundle.
		entries, derr := fs.ReadDir(fsys, ".")
		if derr != nil {
			return broken("The HOPS helper downloads in this HOPS can't be listed: %v", derr)
		}
		for _, e := range entries {
			if e.Name() != ".gitkeep" {
				return broken("The HOPS helper downloads in this HOPS are incomplete: %s is there but manifest.json is missing.", e.Name())
			}
		}
		return &Bundle{State: Absent, Problem: NoBundleMessage}
	}
	if err != nil {
		return broken("The HOPS helper downloads' manifest can't be read: %v", err)
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return broken("The HOPS helper downloads' manifest is damaged: %v", err)
	}
	if m.Version != want {
		return broken("The HOPS helper downloads in this HOPS are version %q, but this HOPS is version %q.", m.Version, want)
	}
	byTarget := map[Target]File{}
	for _, f := range m.Files {
		t := Target{f.OS, f.Arch}
		if !isTarget(t) {
			return broken("The HOPS helper downloads' manifest names a platform HOPS doesn't know: %s/%s.", f.OS, f.Arch)
		}
		if _, dup := byTarget[t]; dup {
			return broken("The HOPS helper downloads' manifest names %s/%s twice.", f.OS, f.Arch)
		}
		if f.Name != FileName(m.Version, t) {
			return broken("The HOPS helper downloads' manifest calls the %s/%s download %q, not %q.", f.OS, f.Arch, f.Name, FileName(m.Version, t))
		}
		if f.Size <= 0 {
			return broken("The HOPS helper downloads' manifest gives %s no size.", f.Name)
		}
		if b, err := hex.DecodeString(f.SHA256); err != nil || len(b) != 32 {
			return broken("The HOPS helper downloads' manifest gives %s no valid SHA-256.", f.Name)
		}
		if fi, err := fs.Stat(fsys, f.Name+".gz"); err != nil || fi.IsDir() || fi.Size() == 0 {
			return broken("The HOPS helper download %s is missing from this HOPS.", f.Name)
		}
		byTarget[t] = f
	}
	var files []File
	var missing []string
	for _, t := range Targets {
		f, ok := byTarget[t]
		if !ok {
			missing = append(missing, t.OS+"/"+t.Arch)
			continue
		}
		files = append(files, f)
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return broken("The HOPS helper downloads in this HOPS are incomplete: none for %s.", strings.Join(missing, ", "))
	}
	return &Bundle{State: Ready, Version: m.Version, Files: files, fsys: fsys}
}

// broken is a bundle that can't be served; the detail is for the log.
func broken(detail string, args ...any) *Bundle {
	return &Bundle{State: Broken, Problem: BrokenMessage, Detail: fmt.Sprintf(detail, args...)}
}

func isTarget(t Target) bool {
	for _, x := range Targets {
		if x == t {
			return true
		}
	}
	return false
}

// Find returns the download called name.
func (b *Bundle) Find(name string) (File, bool) {
	if b == nil || b.State != Ready {
		return File{}, false
	}
	for _, f := range b.Files {
		if f.Name == name {
			return f, true
		}
	}
	return File{}, false
}

// Open returns the download's uncompressed bytes as a stream: a gzip reader
// over the embedded file, so serving it never holds the whole helper in
// memory (Pi Zero RAM).
func (b *Bundle) Open(f File) (io.ReadCloser, error) {
	if b == nil || b.State != Ready {
		return nil, errors.New("no HOPS helper downloads in this HOPS")
	}
	raw, err := b.fsys.Open(f.Name + ".gz")
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(raw)
	if err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("%s.gz is not gzip: %w", f.Name, err)
	}
	return &gzipFile{zr: zr, raw: raw}, nil
}

type gzipFile struct {
	zr  *gzip.Reader
	raw fs.File
}

func (g *gzipFile) Read(p []byte) (int, error) { return g.zr.Read(p) }

func (g *gzipFile) Close() error {
	err := g.zr.Close()
	if cerr := g.raw.Close(); err == nil {
		err = cerr
	}
	return err
}
