package selfinstall

import (
	"errors"

	"golang.org/x/sys/unix"
)

func freeBytes(dir string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	if st.Blocks == 0 { // some disks don't say; that isn't "full"
		return 0, errors.New("the disk doesn't say")
	}
	return int64(st.Bavail) * int64(st.Bsize), nil // #nosec G115 -- a disk's size in bytes fits
}

// diskFull is for Windows, whose full disk isn't ENOSPC.
func diskFull(error) bool { return false }
