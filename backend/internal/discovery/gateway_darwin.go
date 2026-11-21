//go:build darwin

package discovery

import (
	"net"
	"syscall"

	"golang.org/x/net/route"
)

// rtfIfScope marks a default route scoped to one interface (a second
// network or a VPN); the one macOS uses for everything has no scope.
const rtfIfScope = 0x1000000

// systemGateway reads the default IPv4 gateway from the kernel's routing
// table (a routing socket, as netstat -rn does; no command is run).
// Interface-scoped default routes are skipped.
func systemGateway() (string, error) {
	rib, err := route.FetchRIB(syscall.AF_INET, route.RIBTypeRoute, 0)
	if err != nil {
		return "", err
	}
	msgs, err := route.ParseRIB(route.RIBTypeRoute, rib)
	if err != nil {
		return "", err
	}
	for _, m := range msgs {
		rm, ok := m.(*route.RouteMessage)
		if !ok || rm.Flags&syscall.RTF_GATEWAY == 0 || rm.Flags&syscall.RTF_UP == 0 || rm.Flags&rtfIfScope != 0 {
			continue
		}
		if len(rm.Addrs) <= syscall.RTAX_GATEWAY {
			continue
		}
		dst, ok := rm.Addrs[syscall.RTAX_DST].(*route.Inet4Addr)
		if !ok || dst.IP != [4]byte{} {
			continue
		}
		if len(rm.Addrs) > syscall.RTAX_NETMASK {
			if mask, ok := rm.Addrs[syscall.RTAX_NETMASK].(*route.Inet4Addr); ok && mask.IP != [4]byte{} {
				continue
			}
		}
		gw, ok := rm.Addrs[syscall.RTAX_GATEWAY].(*route.Inet4Addr)
		if !ok || gw.IP == [4]byte{} {
			continue
		}
		return net.IP(gw.IP[:]).String(), nil
	}
	return "", errNoDefaultRoute
}
