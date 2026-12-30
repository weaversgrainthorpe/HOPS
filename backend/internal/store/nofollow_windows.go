package store

// noFollow: nothing to add on Windows, where Go opens a file it must make itself (O_CREATE with O_EXCL) without following a link
// at its name.
const noFollow = 0
