package selfinstall

import (
	"errors"
	"io/fs"
	"os"
)

// dontWait: a Windows folder can't hold a pipe.
const dontWait = 0

// lockFile is for the work, which is only done on Linux.
func lockFile(*os.File) error { return errors.ErrUnsupported }

// ownAs is only for a container's image, which Windows doesn't have here: a folder is always renamed whole.
func ownAs(string, fs.FileInfo) error { return nil }
