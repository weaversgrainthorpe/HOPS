package selfinstall

import (
	"errors"
	"io/fs"
)

// dontWait: a Windows folder can't hold a pipe.
const dontWait = 0

// dontFollow, makePipe and isRoots are for the work outside the terminal's session, which is only on Linux.
const dontFollow = 0

func makePipe(string) error { return errors.ErrUnsupported }

func isRoots(fs.FileInfo) bool { return false }

// ownAs is only for a container's image, which Windows doesn't have here: a folder is always renamed whole.
func ownAs(string, fs.FileInfo) error { return nil }
