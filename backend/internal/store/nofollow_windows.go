package store

// noFollow: nothing to add on Windows, where Go opens a file it must make itself (O_CREATE with O_EXCL) without following a link
// at its name. noWait: no pipe is in a folder there.
const (
	noFollow = 0
	noWait   = 0
)
