package api

import (
	"context"
	"net"
	"net/netip"
)

// Tests never look up or fetch from an outside site: the copies of pictures at other sites (Tasks
// 155 and 156) get a resolver that answers every name "doesn't exist" (the sample import files name
// real sites). The tests' own servers are on loopback IP addresses, dialled without a lookup.
func init() {
	pictureCopyLookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		return nil, &net.DNSError{Err: "no such host (tests never look names up)", Name: host, IsNotFound: true}
	}
}
