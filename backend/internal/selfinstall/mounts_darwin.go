package selfinstall

import "golang.org/x/sys/unix"

// macMounts are the folders that something is mounted on. A test has its own.
var macMounts = func() ([]string, error) {
	for room := 64; ; room *= 2 {
		all := make([]unix.Statfs_t, room)
		n, err := unix.Getfsstat(all, unix.MNT_NOWAIT) // what the system knows already: a disk that doesn't answer isn't waited for
		if err != nil {
			return nil, &problem{"couldn't find out which disk is mounted where: " + why(err), err}
		}
		if n == room { // there may be more
			continue
		}
		names := make([]string, n)
		for i := range names {
			names[i] = unix.ByteSliceToString(all[i].Mntonname[:])
		}
		return names, nil
	}
}
