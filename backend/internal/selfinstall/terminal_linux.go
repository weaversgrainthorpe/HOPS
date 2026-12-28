package selfinstall

import (
	"errors"
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func (t *tty) Forget() error {
	conn, err := t.SyscallConn()
	if err != nil {
		return err
	}
	var did error
	return errors.Join(conn.Control(func(fd uintptr) { did = unix.IoctlSetInt(int(fd), unix.TCFLSH, unix.TCIFLUSH) }), did) // #nosec G115 -- an open file's number
}

// OwnAddress is this computer's address on its network, for the line that opens HOPS from another computer. "" when that can't be
// told, and then the screen says to fill it in.
func OwnAddress() string {
	return ownAddress("/proc", func(card string) ([]net.Addr, error) {
		c, err := net.InterfaceByName(card)
		if err != nil {
			return nil, err
		}
		return c.Addrs()
	})
}

// ownAddress is the IPv4 address of the network card that leads out: the one of the default route in proc/net/route, and of the one
// with the lowest metric when there are more, as the kernel takes it.
func ownAddress(proc string, addrs func(card string) ([]net.Addr, error)) string {
	b, err := os.ReadFile(filepath.Join(proc, "net", "route")) // #nosec G304 -- the kernel's own list
	if err != nil {
		return ""
	}
	best, card := int64(math.MaxInt64), ""
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(f[3], 16, 32)
		metric, badMetric := strconv.ParseInt(f[6], 10, 64)
		if err == nil && badMetric == nil && flags&unix.RTF_UP != 0 && flags&unix.RTF_REJECT == 0 && metric < best {
			best, card = metric, f[0]
		}
	}
	if card == "" {
		return ""
	}
	all, err := addrs(card)
	if err != nil {
		return ""
	}
	for _, a := range all {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsGlobalUnicast() {
			return n.IP.String()
		}
	}
	return ""
}
