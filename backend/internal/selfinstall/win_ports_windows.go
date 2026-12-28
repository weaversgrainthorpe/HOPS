package selfinstall

import (
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// golang.org/x/sys hasn't got this call. It gives the programs that listen on a port.
var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

func (windowsCalls) Listeners() ([]listener, error) {
	var all []listener
	for _, family := range []uintptr{windows.AF_INET, windows.AF_INET6} {
		table, err := tcpTable(family)
		if err != nil {
			return nil, err
		}
		some, err := listenersIn(table, family == windows.AF_INET6)
		if err != nil {
			return nil, err
		}
		all = append(all, some...)
	}
	return all, nil
}

func tcpTable(family uintptr) ([]byte, error) {
	const listening = 3 // TCP_TABLE_OWNER_PID_LISTENER
	if err := getExtendedTCPTable.Find(); err != nil {
		return nil, err
	}
	table := make([]byte, 16<<10)
	for range 10 { // the list can grow in between
		size := uint32(len(table)) // #nosec G115 -- it is as long as Windows said
		code, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&table[0])), uintptr(unsafe.Pointer(&size)), 0, family, listening, 0)
		switch err := syscall.Errno(code); err {
		case windows.NO_ERROR:
			return table, nil
		case windows.ERROR_INSUFFICIENT_BUFFER:
			table = make([]byte, size+4<<10)
		default:
			return nil, err
		}
	}
	return nil, errors.New("Windows's list of ports kept growing")
}
