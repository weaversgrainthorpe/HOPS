//go:build !dev

package helperbundle

import "io/fs"

// devSource: release builds only ever serve the bundle built into the binary.
func devSource() (fs.FS, bool) { return nil, false }
