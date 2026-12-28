package selfinstall

import (
	"errors"
	"net"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// console is the window that this command was typed in.
type console struct{ in, out *os.File }

// OpenTerminal is the window that this command was typed in, also when its input or output goes elsewhere. nil without an error: there is none.
func OpenTerminal() (Terminal, error) {
	in, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if errors.Is(err, windows.ERROR_INVALID_HANDLE) || errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return nil, nil
	}
	if err != nil {
		return nil, couldnt("open", "CONIN$", err)
	}
	out, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		_ = in.Close() // nothing was read from it
		return nil, couldnt("open", "CONOUT$", err)
	}
	return &console{in, out}, nil
}

func (c *console) Write(p []byte) (int, error) { return c.out.Write(p) }

// ReadLine takes no more than the line. Ctrl+C ends the reading too, as if nobody was there: its signal is on its way then, and has to be
// first.
func (c *console) ReadLine() (string, error) {
	var line []byte
	for b := make([]byte, 1); ; {
		if n, err := c.in.Read(b); err != nil || n == 0 {
			time.Sleep(time.Second)
			return "", errors.Join(errors.New("the window gave no answer"), err)
		}
		if b[0] == '\n' {
			return strings.TrimSuffix(string(line), "\r"), nil
		}
		line = append(line, b[0])
	}
}

func (c *console) Forget() error {
	conn, err := c.in.SyscallConn()
	if err != nil {
		return err
	}
	var did error
	return errors.Join(conn.Control(func(h uintptr) { did = windows.FlushConsoleInputBuffer(windows.Handle(h)) }), did)
}

// OwnAddress is this computer's address on its network, for the line that opens HOPS from another computer: the one that Windows would send from
// to somewhere else. Nothing is sent. "" when that can't be told, and then the screen says to fill it in.
func OwnAddress() string {
	conn, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer func() { _ = conn.Close() }() // nothing was sent
	if at, ok := conn.LocalAddr().(*net.UDPAddr); ok && at.IP.IsGlobalUnicast() {
		return at.IP.String()
	}
	return ""
}
