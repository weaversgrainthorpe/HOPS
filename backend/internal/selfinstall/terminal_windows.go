package selfinstall

import (
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// console is the window that this command was typed in.
type console struct {
	in  *os.File
	out io.Writer
}

// handle is what one of the standard handles leads to.
func handle(which uint32) givenHandle {
	h, err := windows.GetStdHandle(which)
	if err != nil || h == 0 || h == windows.InvalidHandle {
		return noHandle
	}
	var mode uint32
	if windows.GetConsoleMode(h, &mode) == nil {
		return windowHandle
	}
	if kind, err := windows.GetFileType(h); err != nil || kind == windows.FILE_TYPE_UNKNOWN {
		return noHandle
	}
	return otherHandle
}

func handles() (ask, copied, blind bool) {
	return given(handle(windows.STD_INPUT_HANDLE), handle(windows.STD_OUTPUT_HANDLE), handle(windows.STD_ERROR_HANDLE))
}

// Output is to, or for a program that was given nothing to write to, as Task Scheduler does, a place where all is lost: the work goes on, and
// the log has it.
func Output(to io.Writer) io.Writer {
	if _, _, blind := handles(); blind {
		return io.Discard
	}
	return to
}

// OpenTerminal is the window that this command was typed in, also when its input or output goes elsewhere. nil without an error: there is none.
func OpenTerminal() (Terminal, error) {
	ask, copied, _ := handles()
	if !ask {
		return nil, nil
	}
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
	if copied {
		return &console{in, &alsoIn{out, os.Stdout}}, nil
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
