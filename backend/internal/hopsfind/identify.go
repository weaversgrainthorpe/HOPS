package hopsfind

import (
	"debug/buildinfo"
	"errors"
	"io"
	"io/fs"
	"os"
)

// hopsPackage is the Go package every released HOPS was built from: the Go tools write it into the program, stripped
// or not. The helper's is another.
const hopsPackage = "github.com/weaversgrainthorpe/HOPS/cmd/hops"

// IsHOPS reports whether a program file is HOPS, by the build information inside it: the file's name says nothing, and
// it is never run to ask. A file that can't be read is an error, never "not HOPS"; one that isn't there is not HOPS.
func IsHOPS(program string) (bool, error) {
	st, err := os.Stat(program)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !st.Mode().IsRegular() {
		return false, nil // opening a pipe or a device could wait for ever
	}
	f, err := os.Open(program) // #nosec G304 -- a program found on this computer, only read
	if err != nil {
		return false, err
	}
	defer f.Close()
	r := &watchedReader{from: f}
	info, err := buildinfo.Read(r)
	if r.failed != nil {
		return false, r.failed
	}
	return err == nil && info.Path == hopsPackage, nil // an error here: not a Go program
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
