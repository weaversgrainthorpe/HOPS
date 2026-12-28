package selfinstall

import (
	"errors"

	"golang.org/x/sys/unix"
)

func (t *tty) Forget() error {
	conn, err := t.SyscallConn()
	if err != nil {
		return err
	}
	const typed = 1 // FREAD: what came in, and not what is still on its way to the screen
	var did error
	return errors.Join(conn.Control(func(fd uintptr) { did = unix.IoctlSetPointerInt(int(fd), unix.TIOCFLUSH, typed) }), did) // #nosec G115 -- an open file's number
}
