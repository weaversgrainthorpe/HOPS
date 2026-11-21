//go:build windows

package discovery

import (
	"encoding/binary"
	"net"
	"unsafe"

	"golang.org/x/sys/windows"
)

// systemGateway reads the default IPv4 gateway from Windows' routing table
// (GetIpForwardTable2, as "route print" shows it; no command is run). With
// several, the lowest route metric wins.
func systemGateway() (string, error) {
	var table *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(windows.AF_INET, &table); err != nil {
		return "", err
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	best, bestMetric := "", uint32(0)
	for _, row := range table.Rows() {
		if row.DestinationPrefix.PrefixLength != 0 || row.NextHop.Family != windows.AF_INET {
			continue
		}
		// SOCKADDR_IN: the address is the 4 bytes after family and port.
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], row.NextHop.Data[0])
		if b == [4]byte{} {
			continue
		}
		if best == "" || row.Metric < bestMetric {
			best, bestMetric = net.IP(b[:]).String(), row.Metric
		}
	}
	if best == "" {
		return "", errNoDefaultRoute
	}
	return best, nil
}
