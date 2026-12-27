package selfinstall

import (
	"errors"

	"golang.org/x/sys/unix"
)

// freeBytes leaves out what the disk keeps back for root, though this runs as root: HOPS doesn't.
func freeBytes(dir string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	if st.Blocks == 0 { // some disks don't say; that isn't "full"
		return 0, errors.New("the disk doesn't say")
	}
	size := int64(st.Frsize) // the unit the blocks are counted in; Bsize is only the best size to write
	if size == 0 {
		size = int64(st.Bsize)
	}
	return int64(st.Bavail) * size, nil // #nosec G115 -- a disk's size in bytes fits
}

// diskFull is for Windows, whose full disk isn't ENOSPC.
func diskFull(error) bool { return false }
