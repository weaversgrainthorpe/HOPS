//go:build linux

package discovery

import "os"

// systemGateway reads the default IPv4 gateway from /proc/net/route (no
// command is run).
func systemGateway() (string, error) {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return "", err
	}
	defer f.Close()
	return parseProcNetRoute(f)
}
