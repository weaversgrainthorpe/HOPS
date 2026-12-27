package hopsfind

import (
	"debug/buildinfo"
	"errors"
	"io"
	"io/fs"
	"runtime/debug"
	"slices"
)

// hopsPackage is the Go package every released HOPS was built from: the Go tools write it into the program, stripped
// or not. The helper's is another.
const (
	hopsModule  = "github.com/weaversgrainthorpe/HOPS"
	hopsPackage = hopsModule + "/cmd/hops"
)

// IsHOPS reports whether a program file is HOPS, by the build information inside it: the file's name says nothing, and
// it is never run to ask. A file that can't be read is an error, never "not HOPS"; one that isn't there is not HOPS.
func IsHOPS(program string) (bool, error) {
	f, err := openAtOnce(program)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false, err
	}
	if !st.Mode().IsRegular() {
		return false, nil
	}
	r := &watchedReader{from: f}
	info, err := buildinfo.Read(r)
	if r.failed != nil {
		return false, r.failed
	}
	return err == nil && isHOPSBuild(info), nil // an error here: not a Go program
}

// isHOPSBuild reports whether a Go program was built from HOPS's package, or from its file: "go run cmd/hops/main.go",
// as the guides up to 2.2.1 started it, names no package, only that the program uses the rest of HOPS.
func isHOPSBuild(info *buildinfo.BuildInfo) bool {
	return info.Path == hopsPackage || info.Path == "command-line-arguments" &&
		slices.ContainsFunc(info.Deps, func(m *debug.Module) bool { return m.Path == hopsModule })
}

// watchedReader keeps the first real failure to read, which buildinfo doesn't tell apart from "not a Go program".
type watchedReader struct {
	from   io.ReaderAt
	failed error
}

func (r *watchedReader) ReadAt(b []byte, at int64) (int, error) {
	n, err := r.from.ReadAt(b, at)
	if err != nil && !errors.Is(err, io.EOF) && r.failed == nil {
		r.failed = err
	}
	return n, err
}
