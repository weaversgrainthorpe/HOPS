//go:build dev

package helperbundle

import (
	"io/fs"
	"os"
)

// devDir is the --helper-bundle directory. This file exists only in
// `-tags dev` builds (the e2e suite gives hops-testdev a small fake bundle of
// synthetic bytes); release binaries serve only the bundle built into them.
var devDir string

// SetDevDir sets the directory to read the bundle from instead of the
// embedded one (empty = embedded).
func SetDevDir(dir string) { devDir = dir }

func devSource() (fs.FS, bool) {
	if devDir == "" {
		return nil, false
	}
	return os.DirFS(devDir), true
}
