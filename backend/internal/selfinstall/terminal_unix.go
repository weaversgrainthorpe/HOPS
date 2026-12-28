//go:build !windows

package selfinstall

import (
	"errors"
	"io"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"
)

// tty is the terminal of this session.
type tty struct{ *os.File }

// OpenTerminal is the terminal that this command was typed in, also when its input is a pipe, as in "curl … | sudo bash". nil
// without an error: it wasn't typed in one.
func OpenTerminal() (Terminal, error) {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if errors.Is(err, unix.ENXIO) || errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, couldnt("open", "/dev/tty", err)
	}
	return &tty{f}, nil
}

// Output is where a command writes: as it was given.
func Output(to io.Writer) io.Writer { return to }

// ReadLine takes no more than the line, and none that wasn't ended with Enter.
func (t *tty) ReadLine() (string, error) {
	var line []byte
	for b := make([]byte, 1); ; {
		if _, err := t.Read(b); err != nil {
			return "", err
		}
		if b[0] == '\n' {
			return string(line), nil
		}
		line = append(line, b[0])
	}
}
