package selfinstall

import "io/fs"

// dontWait: a Windows folder can't hold a pipe.
const dontWait = 0

// ownAs is only for a container's image, which Windows doesn't have here: a folder is always renamed whole.
func ownAs(string, fs.FileInfo) error { return nil }
