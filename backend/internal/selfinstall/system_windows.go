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

// makeLogFolder makes the folder of the logs, unless it is there. It is a plain make: the folder has the rights that
// C:\ProgramData gives it, which let every account read what is in it. Closing it takes Windows's own calls.
func makeLogFolder(dir string) error { return os.MkdirAll(dir, 0o700) }

// ownAs is only for a container's image, which Windows doesn't have here: a folder is always renamed whole.
func ownAs(string, fs.FileInfo) error { return nil }
